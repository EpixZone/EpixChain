// Package testutil holds xID helpers for tests. Only test files import it,
// so none of it is built into the chain binary.
package testutil

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"sync"

	"github.com/ethereum/go-ethereum/crypto"

	"github.com/cosmos/evm/x/xid/types"

	"github.com/cosmos/cosmos-sdk/types/bech32"
)

// TestIdentity is an EpixNet identity key for tests.
type TestIdentity struct {
	Key     *ecdsa.PrivateKey
	Address string
}

var testIdentities sync.Map // address -> TestIdentity

// NewTestIdentity derives a deterministic identity key from seed and
// remembers it, so SignLinkForTest can sign for its address.
func NewTestIdentity(seed string) TestIdentity {
	sum := sha256.Sum256([]byte("xid test identity " + seed))
	key, err := crypto.ToECDSA(sum[:])
	if err != nil {
		panic(err)
	}
	addr, err := bech32.ConvertAndEncode(types.IdentityAddressHRP, crypto.PubkeyToAddress(key.PublicKey).Bytes())
	if err != nil {
		panic(err)
	}
	id := TestIdentity{Key: key, Address: addr}
	testIdentities.Store(addr, id)
	return id
}

// TestIdentityAddress returns the address of NewTestIdentity(seed).
func TestIdentityAddress(seed string) string {
	return NewTestIdentity(seed).Address
}

// SignLinkForTest fills in msg.IdentitySignature with the link proof of the
// test identity msg links (made by NewTestIdentity) and returns msg. An
// address that is not a test identity is left without a signature.
func SignLinkForTest(chainID string, msg *types.MsgLinkIdentity) *types.MsgLinkIdentity {
	v, ok := testIdentities.Load(msg.Identity.Address)
	if !ok {
		return msg
	}
	id := v.(TestIdentity)
	msg.IdentitySignature = id.LinkProof(chainID, types.NormalizeName(msg.Name), types.NormalizeTLD(msg.Tld), msg.Owner)
	return msg
}

// SignMessage signs msg the way EpixNet's epix_crypt::sign does and returns
// the 65 raw signature bytes (header 27 + recovery id, r, s).
func (id TestIdentity) SignMessage(msg string) []byte {
	rsv, err := crypto.Sign(types.IdentitySignatureDigest(msg), id.Key)
	if err != nil {
		panic(err)
	}
	sig := make([]byte, types.IdentitySignatureLength)
	sig[0] = 27 + rsv[64]
	copy(sig[1:], rsv[:64])
	return sig
}

// LinkProof returns the identity's signature over the link statement.
func (id TestIdentity) LinkProof(chainID, name, tld, owner string) []byte {
	return id.SignMessage(types.IdentityLinkStatement(chainID, name, tld, owner, id.Address))
}
