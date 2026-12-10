package types

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/crypto"

	"github.com/cosmos/cosmos-sdk/types/bech32"
)

const (
	// IdentityAddressHRP is the bech32 prefix of EpixNet identity addresses.
	// It is fixed by EpixNet, not by the chain's account prefix.
	IdentityAddressHRP = "epix"

	// IdentitySignatureLength is the length of an identity link signature:
	// one header byte (27 + recovery id), then r and s.
	IdentitySignatureLength = 65

	// IdentityProofGas is charged for checking a link proof, the cost of
	// the EVM ecrecover precompile.
	IdentityProofGas uint64 = 3000

	bitcoinSignedMessageMagic = "\x18Bitcoin Signed Message:\n"
)

// IdentityLinkStatement is the text an identity key signs to agree to be
// linked to a name. Every field is in the form the chain stores: name and
// tld in lowercase, owner as the bech32 account address that sends the link.
// The chain ID keeps a proof from being replayed on another chain, and the
// owner keeps it from being used by the name's next owner.
func IdentityLinkStatement(chainID, name, tld, owner, identity string) string {
	return fmt.Sprintf(
		"EpixChain xID identity link\nchain: %s\nname: %s.%s\nowner: %s\nidentity: %s",
		chainID, name, tld, owner, identity,
	)
}

// IdentitySignatureDigest is sha256(sha256(magic || varint(len(msg)) || msg)),
// the digest EpixNet signs for a message (epix_crypt::sign).
func IdentitySignatureDigest(msg string) []byte {
	buf := make([]byte, 0, len(bitcoinSignedMessageMagic)+9+len(msg))
	buf = append(buf, bitcoinSignedMessageMagic...)
	n := uint64(len(msg))
	switch {
	case n < 253:
		buf = append(buf, byte(n))
	case n <= 0xffff:
		buf = append(buf, 253)
		buf = binary.LittleEndian.AppendUint16(buf, uint16(n))
	case n <= 0xffffffff:
		buf = append(buf, 254)
		buf = binary.LittleEndian.AppendUint32(buf, uint32(n))
	default:
		buf = append(buf, 255)
		buf = binary.LittleEndian.AppendUint64(buf, n)
	}
	buf = append(buf, msg...)
	once := sha256.Sum256(buf)
	twice := sha256.Sum256(once[:])
	return twice[:]
}

// IdentityAddressFromSignature recovers the EpixNet identity address that
// signed msg. sig is the 65-byte signature EpixNet makes (base64-decoded):
// a header of 27 to 30 (27 + recovery id, the uncompressed-key form EpixNet
// always uses), then r and s with s in the lower half of the curve order.
// The address is bech32("epix", last 20 bytes of keccak256(X || Y)).
func IdentityAddressFromSignature(msg string, sig []byte) (string, error) {
	if len(sig) != IdentitySignatureLength {
		return "", ErrInvalidIdentityProof.Wrapf("signature must be %d bytes, got %d", IdentitySignatureLength, len(sig))
	}
	header := sig[0]
	if header < 27 || header > 30 {
		return "", ErrInvalidIdentityProof.Wrapf("signature header must be 27 to 30, got %d", header)
	}
	r := new(big.Int).SetBytes(sig[1:33])
	s := new(big.Int).SetBytes(sig[33:65])
	// v is passed as 0: only r and s (in range, s in the lower half) are
	// checked here, the recovery id is checked above.
	if !crypto.ValidateSignatureValues(0, r, s, true) {
		return "", ErrInvalidIdentityProof.Wrap("signature r or s is out of range")
	}

	rsv := make([]byte, IdentitySignatureLength)
	copy(rsv, sig[1:65])
	rsv[64] = header - 27
	pub, err := crypto.SigToPub(IdentitySignatureDigest(msg), rsv)
	if err != nil {
		return "", ErrInvalidIdentityProof.Wrapf("cannot recover the signing key: %s", err)
	}
	addr, err := bech32.ConvertAndEncode(IdentityAddressHRP, crypto.PubkeyToAddress(*pub).Bytes())
	if err != nil {
		return "", ErrInvalidIdentityProof.Wrapf("cannot encode the signer address: %s", err)
	}
	return addr, nil
}

// VerifyIdentityLinkSignature checks that sig is the identity's signature
// over the link statement of (chainID, name, tld, owner, identity).
func VerifyIdentityLinkSignature(chainID, name, tld, owner, identity string, sig []byte) error {
	signer, err := IdentityAddressFromSignature(IdentityLinkStatement(chainID, name, tld, owner, identity), sig)
	if err != nil {
		return err
	}
	if signer != identity {
		return ErrInvalidIdentityProof.Wrapf("the link proof is signed by %s, not by the identity %s", signer, identity)
	}
	return nil
}
