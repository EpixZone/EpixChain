package keeper

import (
	"context"

	"github.com/cosmos/evm/x/xid/types"

	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
)

var _ types.MsgServer = &Keeper{}

// RegisterName handles MsgRegisterName
func (k Keeper) RegisterName(goCtx context.Context, msg *types.MsgRegisterName) (*types.MsgRegisterNameResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(msg.Name), types.NormalizeTLD(msg.Tld)

	ownerAddr, err := sdk.AccAddressFromBech32(msg.Owner)
	if err != nil {
		return nil, err
	}

	if _, err := k.RegisterNameWithCommit(ctx, ownerAddr, tld, name, msg.Secret); err != nil {
		return nil, err
	}

	k.UpdateDomainInTree(ctx, tld, name)

	return &types.MsgRegisterNameResponse{}, nil
}

// CommitName handles MsgCommitName
func (k Keeper) CommitName(goCtx context.Context, msg *types.MsgCommitName) (*types.MsgCommitNameResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)

	ownerAddr, err := sdk.AccAddressFromBech32(msg.Owner)
	if err != nil {
		return nil, err
	}
	if err := k.StoreNameCommit(ctx, ownerAddr, msg.Commitment); err != nil {
		return nil, err
	}
	return &types.MsgCommitNameResponse{}, nil
}

// TransferName handles MsgTransferName
func (k Keeper) TransferName(goCtx context.Context, msg *types.MsgTransferName) (*types.MsgTransferNameResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(msg.Name), types.NormalizeTLD(msg.Tld)

	currentOwner, err := sdk.AccAddressFromBech32(msg.Owner)
	if err != nil {
		return nil, err
	}

	newOwner, err := sdk.AccAddressFromBech32(msg.NewOwner)
	if err != nil {
		return nil, err
	}

	if _, err := k.TransferNameRecord(ctx, currentOwner, newOwner, tld, name); err != nil {
		return nil, err
	}

	k.UpdateDomainInTree(ctx, tld, name)

	return &types.MsgTransferNameResponse{}, nil
}

// UpdateProfile handles MsgUpdateProfile
func (k Keeper) UpdateProfile(goCtx context.Context, msg *types.MsgUpdateProfile) (*types.MsgUpdateProfileResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(msg.Name), types.NormalizeTLD(msg.Tld)

	// Verify name exists and caller is owner
	record, found := k.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}
	if record.Owner != msg.Owner {
		return nil, errorsmod.Wrapf(types.ErrNotOwner, "sender %s is not the owner", msg.Owner)
	}

	k.SetProfileRecord(ctx, tld, name, msg.Profile)
	k.UpdateDomainInTree(ctx, tld, name)
	k.EmitProfileUpdatedEvent(ctx, tld, name, msg.Owner)

	return &types.MsgUpdateProfileResponse{}, nil
}

// SetDNSRecord handles MsgSetDNSRecord
func (k Keeper) SetDNSRecord(goCtx context.Context, msg *types.MsgSetDNSRecord) (*types.MsgSetDNSRecordResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(msg.Name), types.NormalizeTLD(msg.Tld)

	// Verify name exists and caller is owner
	record, found := k.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}
	if record.Owner != msg.Owner {
		return nil, errorsmod.Wrapf(types.ErrNotOwner, "sender %s is not the owner", msg.Owner)
	}

	k.SetDNSRecordEntry(ctx, tld, name, msg.Record)
	k.UpdateDomainInTree(ctx, tld, name)
	k.EmitDNSRecordSetEvent(ctx, tld, name, msg.Record)

	return &types.MsgSetDNSRecordResponse{}, nil
}

// DeleteDNSRecord handles MsgDeleteDNSRecord
func (k Keeper) DeleteDNSRecord(goCtx context.Context, msg *types.MsgDeleteDNSRecord) (*types.MsgDeleteDNSRecordResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(msg.Name), types.NormalizeTLD(msg.Tld)

	// Verify name exists and caller is owner
	record, found := k.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}
	if record.Owner != msg.Owner {
		return nil, errorsmod.Wrapf(types.ErrNotOwner, "sender %s is not the owner", msg.Owner)
	}

	// The record key holds 16 bits of the type. Refuse a larger value here
	// too, for callers that skip ValidateBasic: it would name another record.
	if err := types.ValidateStoredDNSRecordType(msg.RecordType); err != nil {
		return nil, err
	}

	// Verify the DNS record exists
	if _, found := k.GetDNSRecordEntry(ctx, tld, name, msg.RecordType); !found {
		return nil, errorsmod.Wrapf(types.ErrDNSRecordNotFound, "record type %d not found for %s.%s", msg.RecordType, name, tld)
	}

	k.DeleteDNSRecordEntry(ctx, tld, name, msg.RecordType)
	k.UpdateDomainInTree(ctx, tld, name)
	k.EmitDNSRecordDeletedEvent(ctx, tld, name, msg.RecordType)

	return &types.MsgDeleteDNSRecordResponse{}, nil
}

// CreateTLD handles MsgCreateTLD (governance only)
func (k Keeper) CreateTLD(goCtx context.Context, msg *types.MsgCreateTLD) (*types.MsgCreateTLDResponse, error) {
	if k.authority != msg.Authority {
		return nil, errorsmod.Wrapf(govtypes.ErrInvalidSigner, "invalid authority; expected %s, got %s", k.authority, msg.Authority)
	}

	ctx := sdk.UnwrapSDKContext(goCtx)
	tldConfig := msg.TldConfig
	tldConfig.Tld = types.NormalizeTLD(tldConfig.Tld)

	// Check TLD doesn't already exist
	if k.HasTLDConfig(ctx, tldConfig.Tld) {
		return nil, errorsmod.Wrapf(types.ErrTLDAlreadyExists, "TLD %q already exists", tldConfig.Tld)
	}

	k.SetTLDConfig(ctx, tldConfig)

	ctx.EventManager().EmitEvents(sdk.Events{
		sdk.NewEvent(
			"xid_tld_created",
			sdk.NewAttribute("tld", tldConfig.Tld),
		),
	})

	return &types.MsgCreateTLDResponse{}, nil
}

// UpdateTLDConfig handles MsgUpdateTLDConfig (governance only)
func (k Keeper) UpdateTLDConfig(goCtx context.Context, msg *types.MsgUpdateTLDConfig) (*types.MsgUpdateTLDConfigResponse, error) {
	if k.authority != msg.Authority {
		return nil, errorsmod.Wrapf(govtypes.ErrInvalidSigner, "invalid authority; expected %s, got %s", k.authority, msg.Authority)
	}

	ctx := sdk.UnwrapSDKContext(goCtx)
	tldConfig := msg.TldConfig
	tldConfig.Tld = types.NormalizeTLD(tldConfig.Tld)

	// Check TLD exists
	if !k.HasTLDConfig(ctx, tldConfig.Tld) {
		return nil, errorsmod.Wrapf(types.ErrTLDNotFound, "TLD %q not found", tldConfig.Tld)
	}

	k.SetTLDConfig(ctx, tldConfig)

	ctx.EventManager().EmitEvents(sdk.Events{
		sdk.NewEvent(
			"xid_tld_updated",
			sdk.NewAttribute("tld", tldConfig.Tld),
		),
	})

	return &types.MsgUpdateTLDConfigResponse{}, nil
}

// UpdateParams handles MsgUpdateParams (governance only)
func (k Keeper) UpdateParams(goCtx context.Context, msg *types.MsgUpdateParams) (*types.MsgUpdateParamsResponse, error) {
	if k.authority != msg.Authority {
		return nil, errorsmod.Wrapf(govtypes.ErrInvalidSigner, "invalid authority; expected %s, got %s", k.authority, msg.Authority)
	}

	ctx := sdk.UnwrapSDKContext(goCtx)

	if err := k.SetParams(ctx, msg.Params); err != nil {
		return nil, err
	}

	return &types.MsgUpdateParamsResponse{}, nil
}

// LinkIdentity handles MsgLinkIdentity
func (k Keeper) LinkIdentity(goCtx context.Context, msg *types.MsgLinkIdentity) (*types.MsgLinkIdentityResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(msg.Name), types.NormalizeTLD(msg.Tld)

	// Verify name exists and caller is owner
	record, found := k.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}
	if record.Owner != msg.Owner {
		return nil, errorsmod.Wrapf(types.ErrNotOwner, "sender %s is not the owner", msg.Owner)
	}

	if err := k.VerifyIdentityLinkProof(ctx, msg.Owner, tld, name, msg.Identity.Address, msg.IdentitySignature); err != nil {
		return nil, err
	}

	if err := k.SetLinkedIdentityEntry(ctx, tld, name, msg.Identity); err != nil {
		return nil, err
	}

	newRoot := k.RecomputeAndStoreContentRoot(ctx, tld, name)
	k.UpdateDomainInTree(ctx, tld, name)
	k.EmitIdentityLinkedEvents(ctx, tld, name, msg.Identity, newRoot)

	return &types.MsgLinkIdentityResponse{}, nil
}

// UpdateContentRoot is deprecated — content root is now auto-computed from active identities.
func (k Keeper) UpdateContentRoot(_ context.Context, _ *types.MsgUpdateContentRoot) (*types.MsgUpdateContentRootResponse, error) {
	return nil, errorsmod.Wrap(types.ErrInvalidContentRoot, "content root is auto-computed from active identities; manual updates are no longer supported")
}

// UnlinkIdentity handles MsgUnlinkIdentity
func (k Keeper) UnlinkIdentity(goCtx context.Context, msg *types.MsgUnlinkIdentity) (*types.MsgUnlinkIdentityResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(msg.Name), types.NormalizeTLD(msg.Tld)

	// Verify name exists and caller is owner
	record, found := k.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}
	if record.Owner != msg.Owner {
		return nil, errorsmod.Wrapf(types.ErrNotOwner, "sender %s is not the owner", msg.Owner)
	}

	// Verify the linked identity exists and is currently active
	identity, found := k.GetLinkedIdentityEntry(ctx, tld, name, msg.Address)
	if !found {
		return nil, errorsmod.Wrapf(types.ErrIdentityNotFound, "identity %s not found for %s.%s", msg.Address, name, tld)
	}
	if !identity.Active {
		return nil, errorsmod.Wrapf(types.ErrIdentityNotFound, "identity %s is already unlinked for %s.%s", msg.Address, name, tld)
	}

	if err := k.RevokeLinkedIdentityEntry(ctx, tld, name, msg.Address); err != nil {
		return nil, err
	}

	newRoot := k.RecomputeAndStoreContentRoot(ctx, tld, name)
	k.UpdateDomainInTree(ctx, tld, name)
	// The event names the address as stored. A message nested in another
	// one can carry bytes that are not valid UTF-8.
	k.EmitIdentitiesUnlinkedEvents(ctx, tld, name, []string{identity.Address}, newRoot)

	return &types.MsgUnlinkIdentityResponse{}, nil
}

// RemoveIdentity handles MsgRemoveIdentity: the name's owner deletes a
// revoked linked identity record, which frees its slot. The keeper updates the
// name's leaf. Active identities are not touched, so the content root, which
// is built from active identities only, does not change.
func (k Keeper) RemoveIdentity(goCtx context.Context, msg *types.MsgRemoveIdentity) (*types.MsgRemoveIdentityResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(msg.Name), types.NormalizeTLD(msg.Tld)

	// Verify name exists and caller is owner
	record, found := k.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}
	if record.Owner != msg.Owner {
		return nil, errorsmod.Wrapf(types.ErrNotOwner, "sender %s is not the owner", msg.Owner)
	}

	// Emits xid_identity_removed
	if err := k.RemoveLinkedIdentityEntry(ctx, tld, name, msg.Address); err != nil {
		return nil, err
	}

	return &types.MsgRemoveIdentityResponse{}, nil
}

// SetRlnCommitment handles MsgSetRlnCommitment: the name's owner sets (or,
// with an empty commitment, clears) an active linked identity's RLN
// commitment, which then enters the attested state digest and the roster.
func (k Keeper) SetRlnCommitment(goCtx context.Context, msg *types.MsgSetRlnCommitment) (*types.MsgSetRlnCommitmentResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(msg.Name), types.NormalizeTLD(msg.Tld)

	record, found := k.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}
	if record.Owner != msg.Owner {
		return nil, errorsmod.Wrapf(types.ErrNotOwner, "sender %s is not the owner", msg.Owner)
	}
	// Emits xid_rln_commitment_set
	if err := k.SetRlnCommitmentEntry(ctx, tld, name, msg.Address, msg.Commitment); err != nil {
		return nil, err
	}
	k.UpdateDomainInTree(ctx, tld, name)
	return &types.MsgSetRlnCommitmentResponse{}, nil
}

// SetPrimaryName handles MsgSetPrimaryName
func (k Keeper) SetPrimaryName(goCtx context.Context, msg *types.MsgSetPrimaryName) (*types.MsgSetPrimaryNameResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	name, tld := types.NormalizeName(msg.Name), types.NormalizeTLD(msg.Tld)

	ownerAddr, err := sdk.AccAddressFromBech32(msg.Owner)
	if err != nil {
		return nil, err
	}

	// Verify name exists and caller is owner
	record, found := k.GetNameRecord(ctx, tld, name)
	if !found {
		return nil, errorsmod.Wrapf(types.ErrNameNotFound, "%s.%s not found", name, tld)
	}
	if record.Owner != msg.Owner {
		return nil, errorsmod.Wrapf(types.ErrNotOwner, "sender %s is not the owner", msg.Owner)
	}

	k.SetPrimaryNameEntry(ctx, ownerAddr, tld, name)
	k.EmitPrimaryNameSetEvent(ctx, ownerAddr, tld, name)

	return &types.MsgSetPrimaryNameResponse{}, nil
}

// AttestStateDigest handles MsgAttestStateDigest
func (k Keeper) AttestStateDigest(goCtx context.Context, msg *types.MsgAttestStateDigest) (*types.MsgAttestStateDigestResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)

	// Emits xid_attestation_submitted
	if err := k.SubmitAttestation(ctx, msg); err != nil {
		return nil, err
	}

	return &types.MsgAttestStateDigestResponse{}, nil
}
