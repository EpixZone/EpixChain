package types

import (
	"bytes"
	"encoding/hex"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// Msg type URLs
const (
	TypeMsgRegisterName      = "register_name"
	TypeMsgTransferName      = "transfer_name"
	TypeMsgUpdateProfile     = "update_profile"
	TypeMsgSetDNSRecord      = "set_dns_record"
	TypeMsgDeleteDNSRecord   = "delete_dns_record"
	TypeMsgCreateTLD         = "create_tld"
	TypeMsgUpdateTLDConfig   = "update_tld_config"
	TypeMsgUpdateParams      = "update_params"
	TypeMsgAttestStateDigest = "attest_state_digest"
	TypeMsgSetPrimaryName    = "set_primary_name"
)

// GetSigners returns the expected signers for MsgRegisterName.
func (msg *MsgRegisterName) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Owner)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgRegisterName.
func (msg *MsgRegisterName) ValidateBasic() error {
	ownerAddr, err := sdk.AccAddressFromBech32(msg.Owner)
	if err != nil {
		return err
	}
	if err := ValidateOwnerAddress(ownerAddr); err != nil {
		return err
	}
	if err := ValidateName(msg.Name); err != nil {
		return err
	}
	if err := ValidateTLD(msg.Tld); err != nil {
		return err
	}
	return ValidateNameCommitBytes("secret", msg.Secret)
}

// GetSigners returns the expected signers for MsgCommitName.
func (msg *MsgCommitName) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Owner)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgCommitName.
func (msg *MsgCommitName) ValidateBasic() error {
	ownerAddr, err := sdk.AccAddressFromBech32(msg.Owner)
	if err != nil {
		return err
	}
	if err := ValidateOwnerAddress(ownerAddr); err != nil {
		return err
	}
	return ValidateNameCommitBytes("commitment", msg.Commitment)
}

// GetSigners returns the expected signers for MsgTransferName.
func (msg *MsgTransferName) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Owner)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgTransferName.
func (msg *MsgTransferName) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Owner); err != nil {
		return err
	}
	newOwnerAddr, err := sdk.AccAddressFromBech32(msg.NewOwner)
	if err != nil {
		return err
	}
	if err := ValidateOwnerAddress(newOwnerAddr); err != nil {
		return err
	}
	if msg.Owner == msg.NewOwner {
		return ErrInvalidName.Wrap("cannot transfer name to yourself")
	}
	if bytes.Equal(newOwnerAddr, make([]byte, len(newOwnerAddr))) {
		return ErrInvalidName.Wrap("cannot transfer name to the zero address")
	}
	if err := ValidateName(msg.Name); err != nil {
		return err
	}
	return ValidateTLD(msg.Tld)
}

// GetSigners returns the expected signers for MsgUpdateProfile.
func (msg *MsgUpdateProfile) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Owner)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgUpdateProfile.
func (msg *MsgUpdateProfile) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Owner); err != nil {
		return err
	}
	if err := ValidateName(msg.Name); err != nil {
		return err
	}
	if err := ValidateTLD(msg.Tld); err != nil {
		return err
	}
	return ValidateProfile(msg.Profile)
}

// GetSigners returns the expected signers for MsgSetDNSRecord.
func (msg *MsgSetDNSRecord) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Owner)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgSetDNSRecord.
func (msg *MsgSetDNSRecord) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Owner); err != nil {
		return err
	}
	if err := ValidateName(msg.Name); err != nil {
		return err
	}
	if err := ValidateTLD(msg.Tld); err != nil {
		return err
	}
	if err := ValidateDNSRecordType(msg.Record.RecordType); err != nil {
		return err
	}
	if err := ValidateDNSValue(msg.Record.Value); err != nil {
		return err
	}
	return ValidateDNSTTL(msg.Record.Ttl)
}

// GetSigners returns the expected signers for MsgDeleteDNSRecord.
func (msg *MsgDeleteDNSRecord) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Owner)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgDeleteDNSRecord.
func (msg *MsgDeleteDNSRecord) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Owner); err != nil {
		return err
	}
	if err := ValidateName(msg.Name); err != nil {
		return err
	}
	if err := ValidateTLD(msg.Tld); err != nil {
		return err
	}
	return ValidateStoredDNSRecordType(msg.RecordType)
}

// GetSigners returns the expected signers for MsgCreateTLD.
func (msg *MsgCreateTLD) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Authority)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgCreateTLD.
func (msg *MsgCreateTLD) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Authority); err != nil {
		return err
	}
	if err := ValidateTLD(msg.TldConfig.Tld); err != nil {
		return err
	}
	return ValidatePriceTiers(msg.TldConfig.PriceTiers)
}

// GetSigners returns the expected signers for MsgUpdateTLDConfig.
func (msg *MsgUpdateTLDConfig) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Authority)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgUpdateTLDConfig.
func (msg *MsgUpdateTLDConfig) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Authority); err != nil {
		return err
	}
	if err := ValidateTLD(msg.TldConfig.Tld); err != nil {
		return err
	}
	return ValidatePriceTiers(msg.TldConfig.PriceTiers)
}

// GetSigners returns the expected signers for MsgUpdateParams.
func (msg *MsgUpdateParams) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Authority)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgUpdateParams.
func (msg *MsgUpdateParams) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Authority); err != nil {
		return err
	}
	return msg.Params.Validate()
}

// GetSigners returns the expected signers for MsgSetPrimaryName.
func (msg *MsgSetPrimaryName) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Owner)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgSetPrimaryName.
func (msg *MsgSetPrimaryName) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Owner); err != nil {
		return err
	}
	if err := ValidateName(msg.Name); err != nil {
		return err
	}
	return ValidateTLD(msg.Tld)
}

// GetSigners returns the expected signers for MsgAttestStateDigest.
func (msg *MsgAttestStateDigest) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Signer)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgAttestStateDigest.
func (msg *MsgAttestStateDigest) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Signer); err != nil {
		return err
	}
	if len(msg.Digest) != 64 {
		return ErrInvalidAttestation.Wrap("digest must be a 64-character hex SHA-256 hash")
	}
	if _, err := hex.DecodeString(msg.Digest); err != nil {
		return ErrInvalidAttestation.Wrap("digest must contain only hexadecimal characters (0-9, a-f)")
	}
	if msg.Signature == "" {
		return ErrInvalidAttestation.Wrap("signature cannot be empty")
	}
	return nil
}

// GetSigners returns the expected signers for MsgLinkIdentity.
func (msg *MsgLinkIdentity) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Owner)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgLinkIdentity.
func (msg *MsgLinkIdentity) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Owner); err != nil {
		return err
	}
	if err := ValidateName(msg.Name); err != nil {
		return err
	}
	if err := ValidateTLD(msg.Tld); err != nil {
		return err
	}
	if err := ValidateLinkedIdentityFields(msg.Identity.Address, msg.Identity.Label); err != nil {
		return err
	}
	// Empty is allowed for re-linking an identity that is active on the
	// name; the keeper decides (VerifyIdentityLinkProof).
	if n := len(msg.IdentitySignature); n != 0 && n != IdentitySignatureLength {
		return ErrInvalidIdentityProof.Wrapf("identity signature must be empty or %d bytes, got %d", IdentitySignatureLength, n)
	}
	return ValidateRlnCommitment(msg.Identity.RlnCommitment)
}

// GetSigners returns the expected signers for MsgSetRlnCommitment.
func (msg *MsgSetRlnCommitment) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Owner)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgSetRlnCommitment.
func (msg *MsgSetRlnCommitment) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Owner); err != nil {
		return err
	}
	if err := ValidateName(msg.Name); err != nil {
		return err
	}
	if err := ValidateTLD(msg.Tld); err != nil {
		return err
	}
	if msg.Address == "" {
		return ErrInvalidIdentity.Wrap("identity address cannot be empty")
	}
	return ValidateRlnCommitment(msg.Commitment)
}

// GetSigners returns the expected signers for MsgUnlinkIdentity.
func (msg *MsgUnlinkIdentity) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Owner)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgUnlinkIdentity. An
// empty address is not refused here: the precompile of v0.7.5 could link one,
// and such a record must stay unlinkable. Without a record the handler
// answers that the identity was not found.
func (msg *MsgUnlinkIdentity) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Owner); err != nil {
		return err
	}
	if err := ValidateName(msg.Name); err != nil {
		return err
	}
	return ValidateTLD(msg.Tld)
}

// GetSigners returns the expected signers for MsgRemoveIdentity.
func (msg *MsgRemoveIdentity) GetSigners() []sdk.AccAddress {
	signer, _ := sdk.AccAddressFromBech32(msg.Owner)
	return []sdk.AccAddress{signer}
}

// ValidateBasic performs stateless validation for MsgRemoveIdentity. The
// address is not checked here, neither its length nor that it is set, so a
// record linked before those rules existed can still be removed.
func (msg *MsgRemoveIdentity) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Owner); err != nil {
		return err
	}
	if err := ValidateName(msg.Name); err != nil {
		return err
	}
	return ValidateTLD(msg.Tld)
}
