package types

import (
	"crypto/sha256"
	"encoding/binary"

	"github.com/ethereum/go-ethereum/common"

	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

// constants
const (
	// ModuleName defines the module name
	ModuleName = "xid"

	// StoreKey to be used when creating the KVStore
	StoreKey = ModuleName

	// RouterKey to be used for message routing
	RouterKey = ModuleName
)

// ModuleAddress is the native module address for xID
var ModuleAddress common.Address

func init() {
	ModuleAddress = common.BytesToAddress(authtypes.NewModuleAddress(ModuleName).Bytes())
}

// prefix bytes for the xID persistent store
const (
	prefixNameRecord = iota + 1
	prefixOwnerIndex
	prefixProfile
	prefixDNSRecord
	prefixTLDConfig
	prefixParams
	prefixOwnerCount
	prefixGlobalNameCount
	prefixTLDNameCount
	prefixGlobalFeesBurned
	prefixTLDFeesBurned
	prefixLinkedIdentity
	prefixLinkedIdentityReverse
	prefixContentRoot
	prefixStateDigest
	prefixAttestation
	prefixAttestationCount
	prefixAttestationConfig
	prefixPrimaryName
	prefixMerkleNode
	prefixMerkleLeafIndex
	prefixMerkleMetadata
	// prefixDigestBlockTime stores the canonical (>=2/3-agreed) block_time the
	// signed attestations for a digest cover, so the query returns exactly what the
	// validators signed (not the current block's time).
	prefixDigestBlockTime
	// prefixRlnCommitment indexes RLN commitments: [prefix][commitment bytes]
	// -> the identity (tld, name, address) that holds it. One identity per
	// commitment; iterating it in key order lists the roster.
	prefixRlnCommitment
	// prefixNameCommit stores name registration commitments:
	// [prefix][owner (20 bytes)][commitment (32 bytes)] -> commit height.
	prefixNameCommit
	// prefixNameCommitByHeight indexes the same commitments by height for
	// pruning: [prefix][height (8 bytes)][owner (20 bytes)][commitment].
	prefixNameCommitByHeight
)

// KVStore key prefixes
var (
	KeyPrefixNameRecord = []byte{prefixNameRecord}
	KeyPrefixOwnerIndex = []byte{prefixOwnerIndex}
	KeyPrefixProfile    = []byte{prefixProfile}
	KeyPrefixDNSRecord  = []byte{prefixDNSRecord}
	KeyPrefixTLDConfig  = []byte{prefixTLDConfig}
	KeyPrefixParams     = []byte{prefixParams}
	KeyPrefixOwnerCount = []byte{prefixOwnerCount}
	KeyGlobalNameCount  = []byte{prefixGlobalNameCount}
	KeyGlobalFeesBurned = []byte{prefixGlobalFeesBurned}
)

// NameRecordKey returns the store key for a name record: [prefix][len(tld)][tld][name]
func NameRecordKey(tld, name string) []byte {
	tldBytes := []byte(tld)
	nameBytes := []byte(name)
	key := make([]byte, 0, 1+1+len(tldBytes)+len(nameBytes))
	key = append(key, prefixNameRecord)
	key = append(key, byte(len(tldBytes))) //nolint:gosec // G115
	key = append(key, tldBytes...)
	key = append(key, nameBytes...)
	return key
}

// OwnerIndexKey returns the store key for the owner index: [prefix][owner_bytes(20)][len(tld)][tld][name]
func OwnerIndexKey(owner []byte, tld, name string) []byte {
	tldBytes := []byte(tld)
	nameBytes := []byte(name)
	key := make([]byte, 0, 1+20+1+len(tldBytes)+len(nameBytes))
	key = append(key, prefixOwnerIndex)
	key = append(key, padOrTruncate(owner, 20)...)
	key = append(key, byte(len(tldBytes))) //nolint:gosec // G115
	key = append(key, tldBytes...)
	key = append(key, nameBytes...)
	return key
}

// OwnerIndexPrefix returns the prefix for iterating all names owned by an address
func OwnerIndexPrefix(owner []byte) []byte {
	key := make([]byte, 0, 1+20)
	key = append(key, prefixOwnerIndex)
	key = append(key, padOrTruncate(owner, 20)...)
	return key
}

// ProfileKey returns the store key for a profile: [prefix][len(tld)][tld][name]
func ProfileKey(tld, name string) []byte {
	tldBytes := []byte(tld)
	nameBytes := []byte(name)
	key := make([]byte, 0, 1+1+len(tldBytes)+len(nameBytes))
	key = append(key, prefixProfile)
	key = append(key, byte(len(tldBytes))) //nolint:gosec // G115
	key = append(key, tldBytes...)
	key = append(key, nameBytes...)
	return key
}

// DNSRecordKey returns the store key for a DNS record: [prefix][len(tld)][tld][len(name)][name][recordType(2)]
func DNSRecordKey(tld, name string, recordType uint32) []byte {
	tldBytes := []byte(tld)
	nameBytes := []byte(name)
	key := make([]byte, 0, 1+1+len(tldBytes)+1+len(nameBytes)+2)
	key = append(key, prefixDNSRecord)
	key = append(key, byte(len(tldBytes))) //nolint:gosec // G115
	key = append(key, tldBytes...)
	key = append(key, byte(len(nameBytes))) //nolint:gosec // G115
	key = append(key, nameBytes...)
	rt := make([]byte, 2)
	binary.BigEndian.PutUint16(rt, uint16(recordType)) //nolint:gosec // G115
	key = append(key, rt...)
	return key
}

// DNSRecordPrefix returns the prefix for iterating all DNS records for a name
func DNSRecordPrefix(tld, name string) []byte {
	tldBytes := []byte(tld)
	nameBytes := []byte(name)
	key := make([]byte, 0, 1+1+len(tldBytes)+1+len(nameBytes))
	key = append(key, prefixDNSRecord)
	key = append(key, byte(len(tldBytes))) //nolint:gosec // G115
	key = append(key, tldBytes...)
	key = append(key, byte(len(nameBytes))) //nolint:gosec // G115
	key = append(key, nameBytes...)
	return key
}

// TLDConfigKey returns the store key for a TLD config: [prefix][tld]
func TLDConfigKey(tld string) []byte {
	key := make([]byte, 0, 1+len(tld))
	key = append(key, prefixTLDConfig)
	key = append(key, []byte(tld)...)
	return key
}

// OwnerCountKey returns the store key for an owner's name count: [prefix][owner_bytes(20)]
func OwnerCountKey(owner []byte) []byte {
	key := make([]byte, 0, 1+20)
	key = append(key, prefixOwnerCount)
	key = append(key, padOrTruncate(owner, 20)...)
	return key
}

// TLDNameCountKey returns the store key for a TLD's name count: [prefix][tld]
func TLDNameCountKey(tld string) []byte {
	key := make([]byte, 0, 1+len(tld))
	key = append(key, prefixTLDNameCount)
	key = append(key, []byte(tld)...)
	return key
}

// TLDFeesBurnedKey returns the store key for a TLD's burned fee total: [prefix][tld]
func TLDFeesBurnedKey(tld string) []byte {
	key := make([]byte, 0, 1+len(tld))
	key = append(key, prefixTLDFeesBurned)
	key = append(key, []byte(tld)...)
	return key
}

// LinkedIdentityKey returns the store key for a linked identity:
// [prefix][len(tld)][tld][len(name)][name][sha256(address)[:8]]
func LinkedIdentityKey(tld, name, address string) []byte {
	tldBytes := []byte(tld)
	nameBytes := []byte(name)
	addrHash := sha256.Sum256([]byte(address))
	key := make([]byte, 0, 1+1+len(tldBytes)+1+len(nameBytes)+8)
	key = append(key, prefixLinkedIdentity)
	key = append(key, byte(len(tldBytes))) //nolint:gosec // G115
	key = append(key, tldBytes...)
	key = append(key, byte(len(nameBytes))) //nolint:gosec // G115
	key = append(key, nameBytes...)
	key = append(key, addrHash[:8]...)
	return key
}

// LinkedIdentityPrefix returns the prefix for iterating all linked identities for a name
func LinkedIdentityPrefix(tld, name string) []byte {
	tldBytes := []byte(tld)
	nameBytes := []byte(name)
	key := make([]byte, 0, 1+1+len(tldBytes)+1+len(nameBytes))
	key = append(key, prefixLinkedIdentity)
	key = append(key, byte(len(tldBytes))) //nolint:gosec // G115
	key = append(key, tldBytes...)
	key = append(key, byte(len(nameBytes))) //nolint:gosec // G115
	key = append(key, nameBytes...)
	return key
}

// LinkedIdentityReverseKey returns the store key for the identity reverse index:
// [prefix][sha256(address)[:8]]
// The value stores the tld and name that this identity address is linked to.
func LinkedIdentityReverseKey(address string) []byte {
	addrHash := sha256.Sum256([]byte(address))
	key := make([]byte, 0, 1+8)
	key = append(key, prefixLinkedIdentityReverse)
	key = append(key, addrHash[:8]...)
	return key
}

// LinkedIdentityReversePrefix is the prefix of every identity reverse index entry.
func LinkedIdentityReversePrefix() []byte {
	return []byte{prefixLinkedIdentityReverse}
}

// ContentRootKey returns the store key for a content root: [prefix][len(tld)][tld][name]
func ContentRootKey(tld, name string) []byte {
	tldBytes := []byte(tld)
	nameBytes := []byte(name)
	key := make([]byte, 0, 1+1+len(tldBytes)+len(nameBytes))
	key = append(key, prefixContentRoot)
	key = append(key, byte(len(tldBytes))) //nolint:gosec // G115
	key = append(key, tldBytes...)
	key = append(key, nameBytes...)
	return key
}

// StateDigestKey returns the store key for the current state digest: [prefix]
func StateDigestKey() []byte {
	return []byte{prefixStateDigest}
}

// AttestationKey returns the store key for a validator attestation:
// [prefix][sha256(digest)[:8]][sha256(valAddr)[:8]]
func AttestationKey(digest, validatorAddr string) []byte {
	digestHash := sha256.Sum256([]byte(digest))
	addrHash := sha256.Sum256([]byte(validatorAddr))
	key := make([]byte, 0, 1+8+8)
	key = append(key, prefixAttestation)
	key = append(key, digestHash[:8]...)
	key = append(key, addrHash[:8]...)
	return key
}

// AttestationPrefix returns the prefix for iterating all attestations for a digest:
// [prefix][sha256(digest)[:8]]
func AttestationPrefix(digest string) []byte {
	digestHash := sha256.Sum256([]byte(digest))
	key := make([]byte, 0, 1+8)
	key = append(key, prefixAttestation)
	key = append(key, digestHash[:8]...)
	return key
}

// AttestationCountKey returns the store key for an attestation count:
// [prefix][sha256(digest)[:8]]
func AttestationCountKey(digest string) []byte {
	digestHash := sha256.Sum256([]byte(digest))
	key := make([]byte, 0, 1+8)
	key = append(key, prefixAttestationCount)
	key = append(key, digestHash[:8]...)
	return key
}

// AttestationDataPrefixes returns the prefixes of the three kinds of entry
// kept per digest: the attestation count, the signed block time and the
// attestations themselves. In each, the 8 bytes after the prefix are
// sha256(digest)[:8], as returned by AttestationDigestID.
func AttestationDataPrefixes() [][]byte {
	return [][]byte{{prefixAttestationCount}, {prefixDigestBlockTime}, {prefixAttestation}}
}

// AttestationDigestID returns the 8 bytes that stand for a digest in the
// attestation, attestation count and digest block time keys.
func AttestationDigestID(digest string) []byte {
	digestHash := sha256.Sum256([]byte(digest))
	return digestHash[:8]
}

// AttestationConfigKey returns the store key for attestation config: [prefix]
func AttestationConfigKey() []byte {
	return []byte{prefixAttestationConfig}
}

// DigestBlockTimeKey returns the store key for a digest's canonical signed
// block_time: [prefix][sha256(digest)[:8]].
func DigestBlockTimeKey(digest string) []byte {
	digestHash := sha256.Sum256([]byte(digest))
	key := make([]byte, 0, 1+8)
	key = append(key, prefixDigestBlockTime)
	key = append(key, digestHash[:8]...)
	return key
}

// PrimaryNameKey returns the store key for an owner's primary name: [prefix][owner_bytes(20)]
func PrimaryNameKey(owner []byte) []byte {
	key := make([]byte, 0, 1+20)
	key = append(key, prefixPrimaryName)
	key = append(key, padOrTruncate(owner, 20)...)
	return key
}

// PrimaryNamePrefix is the prefix of every primary name entry. The 20 bytes
// after it are the owner address.
func PrimaryNamePrefix() []byte {
	return []byte{prefixPrimaryName}
}

// MerkleNodeKey returns the store key for a Merkle tree node:
// [prefix][level_2bytes_bigendian][index_4bytes_bigendian]
func MerkleNodeKey(level uint16, index uint32) []byte {
	key := make([]byte, 1+2+4)
	key[0] = prefixMerkleNode
	binary.BigEndian.PutUint16(key[1:3], level)
	binary.BigEndian.PutUint32(key[3:7], index)
	return key
}

// MerkleLeafIndexKey returns the store key for a domain's leaf index in the Merkle tree:
// [prefix][len(tld)][tld][name]
func MerkleLeafIndexKey(tld, name string) []byte {
	tldBytes := []byte(tld)
	nameBytes := []byte(name)
	key := make([]byte, 0, 1+1+len(tldBytes)+len(nameBytes))
	key = append(key, prefixMerkleLeafIndex)
	key = append(key, byte(len(tldBytes))) //nolint:gosec // G115
	key = append(key, tldBytes...)
	key = append(key, nameBytes...)
	return key
}

// RlnCommitmentKey returns the store key of an RLN commitment's index
// entry: [prefix][commitment] (the 64 hex characters, so key order is
// commitment order).
func RlnCommitmentKey(commitment string) []byte {
	return append([]byte{prefixRlnCommitment}, []byte(commitment)...)
}

// RlnCommitmentPrefix is the prefix of every RLN commitment index entry.
func RlnCommitmentPrefix() []byte {
	return []byte{prefixRlnCommitment}
}

// MerkleNodePrefix is the prefix of every stored Merkle tree node.
func MerkleNodePrefix() []byte {
	return []byte{prefixMerkleNode}
}

// MerkleLeafIndexPrefix is the prefix of every stored leaf index entry.
func MerkleLeafIndexPrefix() []byte {
	return []byte{prefixMerkleLeafIndex}
}

// MerkleMetadataKey returns the store key for Merkle tree metadata: [prefix]
func MerkleMetadataKey() []byte {
	return []byte{prefixMerkleMetadata}
}

// padOrTruncate ensures the byte slice is exactly the desired length
func padOrTruncate(b []byte, length int) []byte { //nolint:unparam // generic helper, currently only called with 20
	if len(b) >= length {
		return b[:length]
	}
	result := make([]byte, length)
	copy(result[length-len(b):], b)
	return result
}

// NameCommitKey returns the store key of a name registration commitment:
// [prefix][owner][commitment].
func NameCommitKey(owner, commitment []byte) []byte {
	key := make([]byte, 0, 1+len(owner)+len(commitment))
	key = append(key, prefixNameCommit)
	key = append(key, owner...)
	return append(key, commitment...)
}

// NameCommitByHeightPrefix is the prefix of the height index of name
// registration commitments.
func NameCommitByHeightPrefix() []byte {
	return []byte{prefixNameCommitByHeight}
}

// NameCommitByHeightKey returns the height index key of a name registration
// commitment: [prefix][height][owner][commitment].
func NameCommitByHeightKey(height uint64, owner, commitment []byte) []byte {
	key := make([]byte, 0, 9+len(owner)+len(commitment))
	key = append(key, prefixNameCommitByHeight)
	key = binary.BigEndian.AppendUint64(key, height)
	key = append(key, owner...)
	return append(key, commitment...)
}
