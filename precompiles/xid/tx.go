package xid

import (
	"fmt"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"

	"github.com/cosmos/evm/x/xid/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// Every write method below normalizes the name and TLD to their stored
// (lowercase) form and runs the ValidateBasic of the equivalent Cosmos Msg
// before touching state, so the EVM path accepts exactly what the Cosmos tx
// path accepts. Keep the two in step when adding a method or a Msg check.
//
// A write also emits the Cosmos events of the equivalent Msg, through the
// same keeper functions the Msg server uses, next to its EVM log.

// Register handles the register(name, tld, secret) function. It reveals
// the secret of a commitName the caller sent at least one block earlier.
// The registration fee is deducted directly from the caller's bank balance
// and burned via the xID module account.
func (p Precompile) Register(
	ctx sdk.Context,
	contract *vm.Contract,
	stateDB vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("expected 3 arguments, got %d", len(args))
	}

	name, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for name: %T", args[0])
	}
	tld, ok := args[1].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for tld: %T", args[1])
	}

	secret, ok := args[2].([32]byte)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for secret: %T", args[2])
	}

	caller := contract.Caller()
	callerAddr := sdk.AccAddress(caller.Bytes())
	name, tld = types.NormalizeName(name), types.NormalizeTLD(tld)

	msg := &types.MsgRegisterName{Owner: callerAddr.String(), Name: name, Tld: tld, Secret: secret[:]}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}

	// Delegate to the keeper which consumes the commitment and handles
	// validation, fee collection (SendCoinsFromAccountToModule), burning
	// (BurnCoins), and storage.
	primarySet, err := p.xidKeeper.RegisterNameWithCommit(ctx, callerAddr, tld, name, secret[:])
	if err != nil {
		return nil, err
	}

	// Update only this name's leaf, like the Msg server. A full rebuild here
	// cost gas for every registered name and would pass the 16,777,216 per-tx
	// gas cap at about 1,000 names (earlier with a wallet's gas margin).
	p.xidKeeper.UpdateDomainInTree(ctx, tld, name)

	// Emit EVM event
	if err := p.EmitNameRegistered(ctx, stateDB, caller, name, tld); err != nil {
		return nil, err
	}
	// A first name becomes the caller's primary name. Log it as
	// setPrimaryName does.
	if primarySet {
		if err := p.EmitPrimaryNameSet(ctx, stateDB, caller, name, tld); err != nil {
			return nil, err
		}
	}

	return method.Outputs.Pack(true)
}

// TransferName handles the transferName(name, tld, newOwner) function.
func (p Precompile) TransferName(
	ctx sdk.Context,
	contract *vm.Contract,
	stateDB vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("expected 3 arguments, got %d", len(args))
	}

	name, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for name: %T", args[0])
	}
	tld, ok := args[1].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for tld: %T", args[1])
	}
	newOwnerAddr, ok := args[2].(common.Address)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for newOwner: %T", args[2])
	}

	caller := contract.Caller()
	callerAddr := sdk.AccAddress(caller.Bytes())
	newOwner := sdk.AccAddress(newOwnerAddr.Bytes())
	name, tld = types.NormalizeName(name), types.NormalizeTLD(tld)

	msg := &types.MsgTransferName{Owner: callerAddr.String(), NewOwner: newOwner.String(), Name: name, Tld: tld}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}

	transfer, err := p.xidKeeper.TransferNameRecord(ctx, callerAddr, newOwner, tld, name)
	if err != nil {
		return nil, err
	}

	p.xidKeeper.UpdateDomainInTree(ctx, tld, name)

	// Emit EVM event
	if err := p.EmitNameTransferred(ctx, stateDB, caller, newOwnerAddr, name, tld); err != nil {
		return nil, err
	}

	// The transfer revoked the previous owner's active identities. Report
	// each one as unlinkIdentity does, so a client that follows the logs sees
	// the same result as one that reads the state.
	for _, identityAddress := range transfer.RevokedIdentities {
		if err := p.EmitIdentityUnlinked(ctx, stateDB, name, tld, identityAddress); err != nil {
			return nil, err
		}
	}
	if len(transfer.RevokedIdentities) > 0 {
		if err := p.EmitContentRootUpdated(ctx, stateDB, name, tld, transfer.ContentRoot); err != nil {
			return nil, err
		}
	}

	// The primary name follows the ownership. A name that was the caller's
	// primary name is logged as cleared, with an empty name and TLD, which is
	// what getPrimaryName returns for the caller from here on.
	if transfer.PrimaryCleared {
		if err := p.EmitPrimaryNameSet(ctx, stateDB, caller, "", ""); err != nil {
			return nil, err
		}
	}
	if transfer.PrimarySet {
		if err := p.EmitPrimaryNameSet(ctx, stateDB, newOwnerAddr, name, tld); err != nil {
			return nil, err
		}
	}

	return method.Outputs.Pack(true)
}

// UpdateProfile handles the updateProfile(name, tld, avatar, bio) function.
func (p Precompile) UpdateProfile(
	ctx sdk.Context,
	contract *vm.Contract,
	stateDB vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 4 {
		return nil, fmt.Errorf("expected 4 arguments, got %d", len(args))
	}

	name, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for name: %T", args[0])
	}
	tld, ok := args[1].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for tld: %T", args[1])
	}
	avatar, ok := args[2].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for avatar: %T", args[2])
	}
	bio, ok := args[3].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for bio: %T", args[3])
	}

	caller := contract.Caller()
	callerAddr := sdk.AccAddress(caller.Bytes())
	name, tld = types.NormalizeName(name), types.NormalizeTLD(tld)

	profile := types.Profile{
		Avatar: avatar,
		Bio:    bio,
	}
	msg := &types.MsgUpdateProfile{Owner: callerAddr.String(), Name: name, Tld: tld, Profile: profile}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}

	// Verify ownership
	record, found := p.xidKeeper.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, fmt.Errorf("%s.%s not found", name, tld)
	}
	if record.Owner != callerAddr.String() {
		return nil, fmt.Errorf("caller is not the owner of %s.%s", name, tld)
	}

	// The method carries the avatar and the bio only. Metadata, which only
	// MsgUpdateProfile can set, stays as stored.
	if stored, found := p.xidKeeper.GetProfileRecord(ctx, tld, name); found {
		profile.Metadata = stored.Metadata
	}

	p.xidKeeper.SetProfileRecord(ctx, tld, name, profile)

	p.xidKeeper.UpdateDomainInTree(ctx, tld, name)
	p.xidKeeper.EmitProfileUpdatedEvent(ctx, tld, name, callerAddr.String())

	// Emit EVM event
	if err := p.EmitProfileUpdated(ctx, stateDB, caller, name, tld); err != nil {
		return nil, err
	}

	return method.Outputs.Pack(true)
}

// SetDNSRecord handles the setDNSRecord(name, tld, recordType, value, ttl) function.
func (p Precompile) SetDNSRecord(
	ctx sdk.Context,
	contract *vm.Contract,
	stateDB vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 5 {
		return nil, fmt.Errorf("expected 5 arguments, got %d", len(args))
	}

	name, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for name: %T", args[0])
	}
	tld, ok := args[1].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for tld: %T", args[1])
	}
	recordType, ok := args[2].(uint16)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for recordType: %T", args[2])
	}
	value, ok := args[3].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for value: %T", args[3])
	}
	ttl, ok := args[4].(uint32)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for ttl: %T", args[4])
	}

	caller := contract.Caller()
	callerAddr := sdk.AccAddress(caller.Bytes())
	name, tld = types.NormalizeName(name), types.NormalizeTLD(tld)

	dnsRecord := types.DNSRecord{
		RecordType: uint32(recordType),
		Value:      value,
		Ttl:        ttl,
	}
	msg := &types.MsgSetDNSRecord{Owner: callerAddr.String(), Name: name, Tld: tld, Record: dnsRecord}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}

	// Verify ownership
	record, found := p.xidKeeper.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, fmt.Errorf("%s.%s not found", name, tld)
	}
	if record.Owner != callerAddr.String() {
		return nil, fmt.Errorf("caller is not the owner of %s.%s", name, tld)
	}

	p.xidKeeper.SetDNSRecordEntry(ctx, tld, name, dnsRecord)

	p.xidKeeper.UpdateDomainInTree(ctx, tld, name)
	p.xidKeeper.EmitDNSRecordSetEvent(ctx, tld, name, dnsRecord)

	// Emit EVM event
	if err := p.EmitDNSRecordSet(ctx, stateDB, name, tld, recordType, value); err != nil {
		return nil, err
	}

	return method.Outputs.Pack(true)
}

// DeleteDNSRecord handles the deleteDNSRecord(name, tld, recordType) function.
func (p Precompile) DeleteDNSRecord(
	ctx sdk.Context,
	contract *vm.Contract,
	stateDB vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("expected 3 arguments, got %d", len(args))
	}

	name, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for name: %T", args[0])
	}
	tld, ok := args[1].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for tld: %T", args[1])
	}
	recordType, ok := args[2].(uint16)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for recordType: %T", args[2])
	}

	caller := contract.Caller()
	callerAddr := sdk.AccAddress(caller.Bytes())
	name, tld = types.NormalizeName(name), types.NormalizeTLD(tld)

	msg := &types.MsgDeleteDNSRecord{Owner: callerAddr.String(), Name: name, Tld: tld, RecordType: uint32(recordType)}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}

	// Verify ownership
	record, found := p.xidKeeper.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, fmt.Errorf("%s.%s not found", name, tld)
	}
	if record.Owner != callerAddr.String() {
		return nil, fmt.Errorf("caller is not the owner of %s.%s", name, tld)
	}

	// Verify the DNS record exists, as the Cosmos MsgDeleteDNSRecord handler does
	if _, found := p.xidKeeper.GetDNSRecordEntry(ctx, tld, name, uint32(recordType)); !found {
		return nil, fmt.Errorf("record type %d not found for %s.%s", recordType, name, tld)
	}

	p.xidKeeper.DeleteDNSRecordEntry(ctx, tld, name, uint32(recordType))

	p.xidKeeper.UpdateDomainInTree(ctx, tld, name)
	p.xidKeeper.EmitDNSRecordDeletedEvent(ctx, tld, name, uint32(recordType))

	// Emit EVM event
	if err := p.EmitDNSRecordDeleted(ctx, stateDB, name, tld, recordType); err != nil {
		return nil, err
	}

	return method.Outputs.Pack(true)
}

// LinkIdentity handles the linkIdentity(name, tld, identityAddress, label) function.
func (p Precompile) LinkIdentity(
	ctx sdk.Context,
	contract *vm.Contract,
	stateDB vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 6 {
		return nil, fmt.Errorf("expected 6 arguments, got %d", len(args))
	}

	name, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for name: %T", args[0])
	}
	tld, ok := args[1].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for tld: %T", args[1])
	}
	identityAddress, ok := args[2].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for identityAddress: %T", args[2])
	}
	label, ok := args[3].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for label: %T", args[3])
	}
	// The identity's RLN commitment, or "" for none. Linking an address that
	// is already linked to this name replaces its commitment, so "" clears it.
	rlnCommitment, ok := args[4].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for rlnCommitment: %T", args[4])
	}
	// The identity's signature over the link statement (see
	// types.IdentityLinkStatement), proving that it agrees to the link.
	identitySignature, ok := args[5].([]byte)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for identitySignature: %T", args[5])
	}

	caller := contract.Caller()
	callerAddr := sdk.AccAddress(caller.Bytes())
	name, tld = types.NormalizeName(name), types.NormalizeTLD(tld)

	identity := types.LinkedIdentity{
		Address:       identityAddress,
		Label:         label,
		RlnCommitment: rlnCommitment,
	}
	msg := &types.MsgLinkIdentity{
		Owner: callerAddr.String(), Name: name, Tld: tld, Identity: identity, IdentitySignature: identitySignature,
	}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}

	// Verify ownership
	record, found := p.xidKeeper.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, fmt.Errorf("%s.%s not found", name, tld)
	}
	if record.Owner != callerAddr.String() {
		return nil, fmt.Errorf("caller is not the owner of %s.%s", name, tld)
	}

	if err := p.xidKeeper.VerifyIdentityLinkProof(ctx, callerAddr.String(), tld, name, identityAddress, identitySignature); err != nil {
		return nil, err
	}

	if err := p.xidKeeper.SetLinkedIdentityEntry(ctx, tld, name, identity); err != nil {
		return nil, err
	}

	newRoot := p.xidKeeper.RecomputeAndStoreContentRoot(ctx, tld, name)
	p.xidKeeper.UpdateDomainInTree(ctx, tld, name)
	p.xidKeeper.EmitIdentityLinkedEvents(ctx, tld, name, identity, newRoot)

	if err := p.EmitIdentityLinked(ctx, stateDB, name, tld, identityAddress, label); err != nil {
		return nil, err
	}
	if err := p.EmitContentRootUpdated(ctx, stateDB, name, tld, newRoot); err != nil {
		return nil, err
	}

	return method.Outputs.Pack(true)
}

// UnlinkIdentity handles the unlinkIdentity(name, tld, identityAddress) function.
func (p Precompile) UnlinkIdentity(
	ctx sdk.Context,
	contract *vm.Contract,
	stateDB vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("expected 3 arguments, got %d", len(args))
	}

	name, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for name: %T", args[0])
	}
	tld, ok := args[1].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for tld: %T", args[1])
	}
	identityAddress, ok := args[2].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for identityAddress: %T", args[2])
	}

	caller := contract.Caller()
	callerAddr := sdk.AccAddress(caller.Bytes())
	name, tld = types.NormalizeName(name), types.NormalizeTLD(tld)

	msg := &types.MsgUnlinkIdentity{Owner: callerAddr.String(), Name: name, Tld: tld, Address: identityAddress}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}

	// Verify ownership
	record, found := p.xidKeeper.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, fmt.Errorf("%s.%s not found", name, tld)
	}
	if record.Owner != callerAddr.String() {
		return nil, fmt.Errorf("caller is not the owner of %s.%s", name, tld)
	}

	// Verify the linked identity exists and is currently active, as the Cosmos
	// MsgUnlinkIdentity handler does
	existing, found := p.xidKeeper.GetLinkedIdentityEntry(ctx, tld, name, identityAddress)
	if !found {
		return nil, fmt.Errorf("identity %s not found for %s.%s", identityAddress, name, tld)
	}
	if !existing.Active {
		return nil, fmt.Errorf("identity %s is already unlinked for %s.%s", identityAddress, name, tld)
	}

	if err := p.xidKeeper.RevokeLinkedIdentityEntry(ctx, tld, name, identityAddress); err != nil {
		return nil, err
	}

	newRoot := p.xidKeeper.RecomputeAndStoreContentRoot(ctx, tld, name)
	p.xidKeeper.UpdateDomainInTree(ctx, tld, name)
	// The event names the address as stored. A record linked before v0.7.6
	// can have an address that is not valid UTF-8 in calldata, which is
	// stored in its JSON form.
	p.xidKeeper.EmitIdentitiesUnlinkedEvents(ctx, tld, name, []string{existing.Address}, newRoot)

	if err := p.EmitIdentityUnlinked(ctx, stateDB, name, tld, identityAddress); err != nil {
		return nil, err
	}
	if err := p.EmitContentRootUpdated(ctx, stateDB, name, tld, newRoot); err != nil {
		return nil, err
	}

	return method.Outputs.Pack(true)
}

// RemoveIdentity handles the removeIdentity(name, tld, identityAddress) function.
// It deletes a revoked linked identity record, which frees its slot. The
// keeper updates the name's leaf; the content root, built from active
// identities only, does not change.
func (p Precompile) RemoveIdentity(
	ctx sdk.Context,
	contract *vm.Contract,
	stateDB vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("expected 3 arguments, got %d", len(args))
	}

	name, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for name: %T", args[0])
	}
	tld, ok := args[1].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for tld: %T", args[1])
	}
	identityAddress, ok := args[2].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for identityAddress: %T", args[2])
	}

	caller := contract.Caller()
	callerAddr := sdk.AccAddress(caller.Bytes())
	name, tld = types.NormalizeName(name), types.NormalizeTLD(tld)

	msg := &types.MsgRemoveIdentity{Owner: callerAddr.String(), Name: name, Tld: tld, Address: identityAddress}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}

	// Verify ownership
	record, found := p.xidKeeper.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, fmt.Errorf("%s.%s not found", name, tld)
	}
	if record.Owner != callerAddr.String() {
		return nil, fmt.Errorf("caller is not the owner of %s.%s", name, tld)
	}

	// Checks that the record exists and is revoked, deletes it, calls
	// UpdateDomainInTree(ctx, tld, name) and emits xid_identity_removed, as
	// the Cosmos MsgRemoveIdentity handler does.
	if err := p.xidKeeper.RemoveLinkedIdentityEntry(ctx, tld, name, identityAddress); err != nil {
		return nil, err
	}

	if err := p.EmitIdentityRemoved(ctx, stateDB, name, tld, identityAddress); err != nil {
		return nil, err
	}

	return method.Outputs.Pack(true)
}

// AttestStateDigest handles the attestStateDigest(digest, signature) function.
func (p Precompile) AttestStateDigest(
	ctx sdk.Context,
	contract *vm.Contract,
	stateDB vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("expected 2 arguments, got %d", len(args))
	}

	digest, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for digest: %T", args[0])
	}
	signature, ok := args[1].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for signature: %T", args[1])
	}

	caller := contract.Caller()
	callerAddr := sdk.AccAddress(caller.Bytes())

	msg := &types.MsgAttestStateDigest{
		Signer:    callerAddr.String(),
		Digest:    digest,
		Signature: signature,
	}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}

	// Stores the attestation and emits xid_attestation_submitted
	if err := p.xidKeeper.SubmitAttestation(ctx, msg); err != nil {
		return nil, err
	}

	return method.Outputs.Pack(true)
}

// SetPrimaryName handles the setPrimaryName(name, tld) function.
func (p Precompile) SetPrimaryName(
	ctx sdk.Context,
	contract *vm.Contract,
	stateDB vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("expected 2 arguments, got %d", len(args))
	}

	name, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for name: %T", args[0])
	}
	tld, ok := args[1].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for tld: %T", args[1])
	}

	caller := contract.Caller()
	callerAddr := sdk.AccAddress(caller.Bytes())
	name, tld = types.NormalizeName(name), types.NormalizeTLD(tld)

	msg := &types.MsgSetPrimaryName{Owner: callerAddr.String(), Name: name, Tld: tld}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}

	// Verify ownership
	record, found := p.xidKeeper.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, fmt.Errorf("%s.%s not found", name, tld)
	}
	if record.Owner != callerAddr.String() {
		return nil, fmt.Errorf("caller is not the owner of %s.%s", name, tld)
	}

	p.xidKeeper.SetPrimaryNameEntry(ctx, callerAddr, tld, name)
	p.xidKeeper.EmitPrimaryNameSetEvent(ctx, callerAddr, tld, name)

	// Emit EVM event
	if err := p.EmitPrimaryNameSet(ctx, stateDB, caller, name, tld); err != nil {
		return nil, err
	}

	return method.Outputs.Pack(true)
}

// UpdateContentRoot is deprecated — content root is auto-computed from active linked identities.
func (p Precompile) UpdateContentRoot(
	_ sdk.Context,
	_ *vm.Contract,
	_ vm.StateDB,
	_ *abi.Method,
	_ []interface{},
) ([]byte, error) {
	return nil, fmt.Errorf("updateContentRoot is deprecated; content root is auto-computed from active linked identities")
}

// CommitName handles the commitName(commitment) function: the first step of
// a registration. commitment is
// sha256(abi.encodePacked(name, bytes1(0), tld, bytes1(0), msg.sender, secret)),
// and register(name, tld, secret) reveals it from the next block on.
func (p Precompile) CommitName(
	ctx sdk.Context,
	contract *vm.Contract,
	stateDB vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("expected 1 argument, got %d", len(args))
	}
	commitment, ok := args[0].([32]byte)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for commitment: %T", args[0])
	}

	caller := contract.Caller()
	callerAddr := sdk.AccAddress(caller.Bytes())

	msg := &types.MsgCommitName{Owner: callerAddr.String(), Commitment: commitment[:]}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}

	if err := p.xidKeeper.StoreNameCommit(ctx, callerAddr, commitment[:]); err != nil {
		return nil, err
	}

	if err := p.EmitNameCommitted(ctx, stateDB, caller, commitment); err != nil {
		return nil, err
	}

	return method.Outputs.Pack(true)
}

// SetRlnCommitment handles the setRlnCommitment(name, tld, identityAddress,
// rlnCommitment) function: the name's owner sets (or, with "", clears) an
// active linked identity's RLN commitment.
func (p Precompile) SetRlnCommitment(
	ctx sdk.Context,
	contract *vm.Contract,
	stateDB vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 4 {
		return nil, fmt.Errorf("expected 4 arguments, got %d", len(args))
	}

	name, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for name: %T", args[0])
	}
	tld, ok := args[1].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for tld: %T", args[1])
	}
	identityAddress, ok := args[2].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for identityAddress: %T", args[2])
	}
	rlnCommitment, ok := args[3].(string)
	if !ok {
		return nil, fmt.Errorf("invalid argument type for rlnCommitment: %T", args[3])
	}

	caller := contract.Caller()
	callerAddr := sdk.AccAddress(caller.Bytes())
	name, tld = types.NormalizeName(name), types.NormalizeTLD(tld)

	msg := &types.MsgSetRlnCommitment{
		Owner: callerAddr.String(), Name: name, Tld: tld, Address: identityAddress, Commitment: rlnCommitment,
	}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}

	record, found := p.xidKeeper.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, fmt.Errorf("%s.%s not found", name, tld)
	}
	if record.Owner != callerAddr.String() {
		return nil, fmt.Errorf("caller is not the owner of %s.%s", name, tld)
	}

	// Emits xid_rln_commitment_set, like the Msg server.
	if err := p.xidKeeper.SetRlnCommitmentEntry(ctx, tld, name, identityAddress, rlnCommitment); err != nil {
		return nil, err
	}
	p.xidKeeper.UpdateDomainInTree(ctx, tld, name)

	if err := p.EmitRlnCommitmentSet(ctx, stateDB, name, tld, identityAddress, rlnCommitment); err != nil {
		return nil, err
	}

	return method.Outputs.Pack(true)
}
