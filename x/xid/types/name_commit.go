package types

import (
	"crypto/sha256"
)

const (
	// NameCommitLength is the length of a name registration commitment and
	// of the secret hashed into it, in bytes.
	NameCommitLength = 32

	// NameCommitMinAgeBlocks is how many blocks a commitment must be old
	// before MsgRegisterName can reveal it. One block is enough: the
	// commitment hides the name, so nobody can commit to a name they first
	// see in a pending registration and still register it before its owner.
	NameCommitMinAgeBlocks uint64 = 1

	// NameCommitMaxAgeBlocks is the oldest a commitment can be when it is
	// revealed: 14,400 blocks, about a day at 6 second blocks. Older
	// commitments are pruned.
	NameCommitMaxAgeBlocks uint64 = 14400

	// NameCommitPruneLimit is the most expired commitments pruned in one block.
	NameCommitPruneLimit = 1000
)

// ComputeNameCommitment returns the commitment a MsgCommitName stores for a
// registration of name.tld by owner:
//
//	sha256(name || 0x00 || tld || 0x00 || owner || secret)
//
// name and tld are the stored (lowercase) forms, owner is the 20-byte account
// address and secret the 32 bytes revealed by MsgRegisterName. In Solidity:
// sha256(abi.encodePacked(name, bytes1(0), tld, bytes1(0), owner, secret)).
// The owner is part of the hash so that a commitment copied by another
// account is of no use to it.
func ComputeNameCommitment(name, tld string, owner, secret []byte) []byte {
	h := sha256.New()
	h.Write([]byte(name))
	h.Write([]byte{0})
	h.Write([]byte(tld))
	h.Write([]byte{0})
	h.Write(owner)
	h.Write(secret)
	return h.Sum(nil)
}

// ValidateNameCommitBytes checks the length of a commitment or a secret.
func ValidateNameCommitBytes(field string, bz []byte) error {
	if len(bz) != NameCommitLength {
		return ErrInvalidNameCommit.Wrapf("%s must be %d bytes, got %d", field, NameCommitLength, len(bz))
	}
	return nil
}
