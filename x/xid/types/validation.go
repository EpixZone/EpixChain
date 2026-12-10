package types

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"unicode/utf8"

	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
)

// OwnerAddressLength is the byte length of an address that can own a name.
// The owner index, owner count and primary name keys hold exactly this many
// address bytes.
const OwnerAddressLength = 20

// ValidateOwnerAddress checks that an address can own a name. Bech32 decoding
// accepts addresses of up to 255 bytes, but the owner keys keep 20 bytes: a
// longer owner would be indexed under the 20-byte address its first bytes
// spell, and a shorter one under a zero-padded address.
func ValidateOwnerAddress(addr []byte) error {
	if len(addr) != OwnerAddressLength {
		return errortypes.ErrInvalidAddress.Wrapf("a name owner address must be %d bytes, got %d", OwnerAddressLength, len(addr))
	}
	return nil
}

// nameRegex matches lowercase alphanumeric names with hyphens (no leading/trailing hyphens)
var nameRegex = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// tldRegex matches lowercase alphabetic TLD strings
var tldRegex = regexp.MustCompile(`^[a-z]{2,16}$`)

// NormalizeName returns the canonical form of a name label: the lowercase form
// under which RegisterNameRecord stores it. Every entry point that looks a name
// up by its store key must normalize with this first.
func NormalizeName(name string) string {
	return strings.ToLower(name)
}

// NormalizeTLD returns the canonical (lowercase) form of a TLD, as used in
// every store key.
func NormalizeTLD(tld string) string {
	return strings.ToLower(tld)
}

// MaxNameLabelLength is the longest name label any message accepts, in
// characters. The max_name_length param can only narrow it: a param above it
// would have no effect, and a min_name_length above it would refuse every
// registration.
const MaxNameLabelLength = 64

// ValidateName checks that a name label is valid
func ValidateName(name string) error {
	if len(name) == 0 {
		return ErrInvalidName.Wrap("name cannot be empty")
	}
	if len(name) > MaxNameLabelLength {
		return ErrInvalidName.Wrapf("name exceeds maximum length of %d characters", MaxNameLabelLength)
	}
	name = strings.ToLower(name)
	if !nameRegex.MatchString(name) {
		return ErrInvalidName.Wrap("name must be lowercase alphanumeric with optional hyphens, cannot start or end with a hyphen")
	}
	return nil
}

// ValidateTLD checks that a TLD string is valid
func ValidateTLD(tld string) error {
	if len(tld) == 0 {
		return ErrInvalidTLD.Wrap("TLD cannot be empty")
	}
	tld = strings.ToLower(tld)
	if !tldRegex.MatchString(tld) {
		return ErrInvalidTLD.Wrap("TLD must be 2-16 lowercase alphabetic characters")
	}
	return nil
}

// ValidatePriceTiers checks that a set of price tiers is well-formed:
// at least one tier, positive prices, positive MaxLength, no duplicates, sorted ascending.
func ValidatePriceTiers(tiers []PriceTier) error {
	if len(tiers) == 0 {
		return ErrInvalidPriceTier.Wrap("at least one price tier is required")
	}

	seen := make(map[uint32]bool, len(tiers))
	var prevMax uint32
	for i, tier := range tiers {
		if tier.MaxLength == 0 {
			return ErrInvalidPriceTier.Wrapf("tier %d: max_length must be greater than 0", i)
		}
		if !tier.Price.IsPositive() {
			return ErrInvalidPriceTier.Wrapf("tier %d: price must be positive", i)
		}
		if seen[tier.MaxLength] {
			return ErrInvalidPriceTier.Wrapf("tier %d: duplicate max_length %d", i, tier.MaxLength)
		}
		seen[tier.MaxLength] = true
		if i > 0 && tier.MaxLength <= prevMax {
			return ErrInvalidPriceTier.Wrapf("tier %d: max_length %d must be greater than previous tier's %d (tiers must be sorted ascending)", i, tier.MaxLength, prevMax)
		}
		prevMax = tier.MaxLength
	}

	return nil
}

// validDNSRecordTypes is the set of supported DNS record types.
var validDNSRecordTypes = map[uint32]bool{
	DNSRecordTypeA:       true,
	DNSRecordTypeNS:      true,
	DNSRecordTypeCNAME:   true,
	DNSRecordTypeMX:      true,
	DNSRecordTypeTXT:     true,
	DNSRecordTypeAAAA:    true,
	DNSRecordTypeSRV:     true,
	DNSRecordTypeEpixNet: true,
}

// ValidateDNSRecordType checks that a record type is in the supported set.
func ValidateDNSRecordType(rt uint32) error {
	if !validDNSRecordTypes[rt] {
		return ErrInvalidDNSRecord.Wrapf("unsupported record type %d", rt)
	}
	return nil
}

// MaxDNSRecordType is the largest record type the DNS record key can hold:
// the key keeps 16 bits of the type.
const MaxDNSRecordType uint32 = 65535

// ValidateStoredDNSRecordType checks a record type that names an existing
// record, as in a delete. It does not require a supported type, so a record
// of a type that is no longer (or was never) in the supported set can still
// be deleted. That includes type 0, which the precompile of v0.7.5 stored
// without a check. It does require the type to fit the record key: a larger
// value would be cut to 16 bits and name the record of another type.
func ValidateStoredDNSRecordType(rt uint32) error {
	if rt > MaxDNSRecordType {
		return ErrInvalidDNSRecord.Wrapf("record type %d is above the maximum of %d", rt, MaxDNSRecordType)
	}
	return nil
}

const (
	// MaxDNSTTL is the maximum allowed TTL (7 days).
	MaxDNSTTL uint32 = 604800
	// MinDNSTTL is the minimum allowed TTL (60 seconds). TTL=0 is also allowed (resolver default).
	MinDNSTTL uint32 = 60
	// MaxDNSValueLength is the maximum length of a DNS record value.
	MaxDNSValueLength = 1024
)

// ValidateDNSValue checks a DNS record value: not empty, within the size
// limit, and valid UTF-8 so the stored JSON holds exactly the text sent.
func ValidateDNSValue(value string) error {
	if value == "" {
		return ErrInvalidDNSRecord.Wrap("record value cannot be empty")
	}
	if len(value) > MaxDNSValueLength {
		return ErrInvalidDNSRecord.Wrapf("record value exceeds maximum length of %d characters", MaxDNSValueLength)
	}
	if !utf8.ValidString(value) {
		return ErrInvalidDNSRecord.Wrap("record value must be valid UTF-8")
	}
	return nil
}

// ValidateDNSTTL checks that a TTL is within acceptable bounds.
// TTL=0 is allowed (means "use resolver default").
func ValidateDNSTTL(ttl uint32) error {
	if ttl == 0 {
		return nil
	}
	if ttl < MinDNSTTL {
		return ErrInvalidDNSRecord.Wrapf("TTL %d is below minimum of %d seconds", ttl, MinDNSTTL)
	}
	if ttl > MaxDNSTTL {
		return ErrInvalidDNSRecord.Wrapf("TTL %d exceeds maximum of %d seconds (7 days)", ttl, MaxDNSTTL)
	}
	return nil
}

// ValidateHexDigest checks that a string is a valid hex-encoded digest of the expected length.
func ValidateHexDigest(digest string, expectedLen int) error {
	if len(digest) != expectedLen {
		return fmt.Errorf("digest must be %d characters, got %d", expectedLen, len(digest))
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return fmt.Errorf("digest must be valid hexadecimal: %w", err)
	}
	return nil
}

// Linked identity limits. The xID xite shows the record cap to name owners,
// so keep its constant in step when changing MaxLinkedIdentitiesPerName.
const (
	// MaxLinkedIdentitiesPerName is the number of linked identity records a
	// name may hold, active and revoked together. A revoked record stays until
	// the owner removes it with MsgRemoveIdentity, which frees its slot.
	MaxLinkedIdentitiesPerName = 32
	// MaxIdentityLabelLength is the maximum length of an identity label, in bytes.
	MaxIdentityLabelLength = 64
	// MaxIdentityAddressLength is the maximum length of an identity address, in bytes.
	MaxIdentityAddressLength = 128
)

// ValidateLinkedIdentityFields checks the size limits of a linked identity's
// address and label.
//
// Both must be valid UTF-8. Records are stored as JSON, and the JSON encoder
// replaces every byte that is not valid UTF-8 with U+FFFD. The record key is
// built from the address as given, so an address with such bytes was stored
// under a key that the address in the record no longer leads to, and two
// different addresses could be stored as the same string. The precompile
// takes these strings from EVM calldata, which can hold any bytes.
func ValidateLinkedIdentityFields(address, label string) error {
	if address == "" {
		return ErrInvalidIdentity.Wrap("identity address cannot be empty")
	}
	if !utf8.ValidString(address) {
		return ErrInvalidIdentity.Wrap("identity address must be valid UTF-8")
	}
	if !utf8.ValidString(label) {
		return ErrInvalidIdentity.Wrap("identity label must be valid UTF-8")
	}
	if len(address) > MaxIdentityAddressLength {
		return ErrInvalidIdentity.Wrapf("identity address is too long: %d bytes, the maximum is %d", len(address), MaxIdentityAddressLength)
	}
	if len(label) > MaxIdentityLabelLength {
		return ErrInvalidIdentity.Wrapf("identity label is too long: %d bytes, the maximum is %d", len(label), MaxIdentityLabelLength)
	}
	return nil
}

// Profile validation constants
const (
	MaxAvatarLength        = 256
	MaxBioLength           = 512
	MaxProfileMetadataKeys = 20
	MaxMetadataKeyLength   = 64
	MaxMetadataValueLength = 256
)

// ValidateProfile checks that a profile's fields are within size limits and
// valid UTF-8, so the stored JSON holds exactly the text that was sent.
func ValidateProfile(profile Profile) error {
	if !utf8.ValidString(profile.Avatar) {
		return ErrInvalidProfile.Wrap("avatar must be valid UTF-8")
	}
	if !utf8.ValidString(profile.Bio) {
		return ErrInvalidProfile.Wrap("bio must be valid UTF-8")
	}
	if len(profile.Avatar) > MaxAvatarLength {
		return ErrInvalidProfile.Wrapf("avatar exceeds maximum length of %d characters", MaxAvatarLength)
	}
	if len(profile.Bio) > MaxBioLength {
		return ErrInvalidProfile.Wrapf("bio exceeds maximum length of %d characters", MaxBioLength)
	}
	if len(profile.Metadata) > MaxProfileMetadataKeys {
		return ErrInvalidProfile.Wrapf("metadata exceeds maximum of %d entries", MaxProfileMetadataKeys)
	}
	for i, kv := range profile.Metadata {
		if len(kv.Key) == 0 {
			return ErrInvalidProfile.Wrapf("metadata entry %d: key cannot be empty", i)
		}
		if len(kv.Key) > MaxMetadataKeyLength {
			return ErrInvalidProfile.Wrapf("metadata entry %d: key exceeds maximum length of %d characters", i, MaxMetadataKeyLength)
		}
		if len(kv.Value) > MaxMetadataValueLength {
			return ErrInvalidProfile.Wrapf("metadata entry %d: value exceeds maximum length of %d characters", i, MaxMetadataValueLength)
		}
		if !utf8.ValidString(kv.Key) || !utf8.ValidString(kv.Value) {
			return ErrInvalidProfile.Wrapf("metadata entry %d: key and value must be valid UTF-8", i)
		}
	}
	return nil
}

// bn254ScalarModulus is the order of the BN254 scalar field, the field RLN
// identity commitments live in.
var bn254ScalarModulus, _ = new(big.Int).SetString(
	"21888242871839275222246405745257275088548364400416034343698204186575808495617", 10)

// ValidateRlnCommitment checks an RLN membership commitment: 64 lowercase
// hex characters, the 32-byte little-endian encoding of a nonzero BN254
// scalar field element (the canonical serialization RLN implementations such
// as zerokit use). The empty string means "no commitment".
func ValidateRlnCommitment(commitment string) error {
	if commitment == "" {
		return nil
	}
	if len(commitment) != 64 {
		return ErrInvalidRlnCommitment.Wrap("must be 64 hex characters")
	}
	for _, c := range commitment {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return ErrInvalidRlnCommitment.Wrap("must be lowercase hex")
		}
	}
	le, err := hex.DecodeString(commitment)
	if err != nil {
		return ErrInvalidRlnCommitment.Wrap("must be lowercase hex")
	}
	be := make([]byte, len(le))
	for i, b := range le {
		be[len(le)-1-i] = b
	}
	value := new(big.Int).SetBytes(be)
	if value.Sign() == 0 || value.Cmp(bn254ScalarModulus) >= 0 {
		return ErrInvalidRlnCommitment.Wrap("must be a nonzero BN254 scalar field element (32 bytes, little-endian)")
	}
	return nil
}
