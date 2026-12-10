package types_test

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"

	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"
)

const (
	proofChain = "epix_1916-1"
	proofOwner = "epix1owner"
)

func TestIdentityLinkStatement_Format(t *testing.T) {
	require.Equal(t,
		"EpixChain xID identity link\nchain: epix_1916-1\nname: alice.epix\nowner: epix1owner\nidentity: epix1id",
		types.IdentityLinkStatement(proofChain, "alice", "epix", proofOwner, "epix1id"),
	)
}

func TestVerifyIdentityLinkSignature(t *testing.T) {
	id := xidtestutil.NewTestIdentity("phone")
	other := xidtestutil.NewTestIdentity("laptop")
	sig := id.LinkProof(proofChain, "alice", "epix", proofOwner)

	require.NoError(t, types.VerifyIdentityLinkSignature(proofChain, "alice", "epix", proofOwner, id.Address, sig))

	// Every field of the statement is bound.
	for _, tc := range []struct {
		name                         string
		chain, n, tld, owner, target string
	}{
		{"another chain", "epix_1917-1", "alice", "epix", proofOwner, id.Address},
		{"another name", proofChain, "bob", "epix", proofOwner, id.Address},
		{"another tld", proofChain, "alice", "xyz", proofOwner, id.Address},
		{"another owner (the name's next owner)", proofChain, "alice", "epix", "epix1next", id.Address},
		{"another identity", proofChain, "alice", "epix", proofOwner, other.Address},
	} {
		err := types.VerifyIdentityLinkSignature(tc.chain, tc.n, tc.tld, tc.owner, tc.target, sig)
		require.ErrorIs(t, err, types.ErrInvalidIdentityProof, tc.name)
	}

	// Signed by another key.
	err := types.VerifyIdentityLinkSignature(proofChain, "alice", "epix", proofOwner, id.Address,
		other.SignMessage(types.IdentityLinkStatement(proofChain, "alice", "epix", proofOwner, id.Address)))
	require.ErrorIs(t, err, types.ErrInvalidIdentityProof)
	require.ErrorContains(t, err, other.Address)
}

func TestIdentityAddressFromSignature_RejectsNonCanonicalForms(t *testing.T) {
	id := xidtestutil.NewTestIdentity("phone")
	const msg = "a message"
	sig := id.SignMessage(msg)
	got, err := types.IdentityAddressFromSignature(msg, sig)
	require.NoError(t, err)
	require.Equal(t, id.Address, got)

	// Wrong lengths.
	for _, n := range []int{0, 64, 66} {
		_, err := types.IdentityAddressFromSignature(msg, make([]byte, n))
		require.ErrorIs(t, err, types.ErrInvalidIdentityProof)
	}

	// The compressed-key headers (31-34) are a second encoding of the same
	// signature; EpixNet never makes them.
	compressed := append([]byte{}, sig...)
	compressed[0] += 4
	_, err = types.IdentityAddressFromSignature(msg, compressed)
	require.ErrorContains(t, err, "header must be 27 to 30")

	// The high-s twin of a valid signature is refused too.
	n := crypto.S256().Params().N
	s := new(big.Int).SetBytes(sig[33:65])
	highS := new(big.Int).Sub(n, s).FillBytes(make([]byte, 32))
	// The twin recovers with the other parity: header 27 <-> 28.
	twin := append(append([]byte{55 - sig[0]}, sig[1:33]...), highS...)
	_, err = types.IdentityAddressFromSignature(msg, twin)
	require.ErrorContains(t, err, "out of range")
}

// Messages of 253 bytes or more get a three-byte length prefix in the
// Bitcoin signed message format.
func TestIdentityAddressFromSignature_LongMessage(t *testing.T) {
	id := xidtestutil.NewTestIdentity("phone")
	msg := string(make([]byte, 300))
	got, err := types.IdentityAddressFromSignature(msg, id.SignMessage(msg))
	require.NoError(t, err)
	require.Equal(t, id.Address, got)
}

func TestComputeNameCommitment_BindsEveryInput(t *testing.T) {
	owner := make([]byte, 20)
	secret := make([]byte, 32)
	base := types.ComputeNameCommitment("alice", "epix", owner, secret)
	require.Len(t, base, types.NameCommitLength)

	owner2 := append([]byte{}, owner...)
	owner2[0] = 1
	secret2 := append([]byte{}, secret...)
	secret2[0] = 1
	for _, c := range [][]byte{
		types.ComputeNameCommitment("alicf", "epix", owner, secret),
		types.ComputeNameCommitment("alice", "epiy", owner, secret),
		types.ComputeNameCommitment("alice", "epix", owner2, secret),
		types.ComputeNameCommitment("alice", "epix", owner, secret2),
		// The separator keeps "ab" + "c" apart from "a" + "bc".
		types.ComputeNameCommitment("alic", "eepix", owner, secret),
	} {
		require.NotEqual(t, base, c)
	}
}

// The xID xite (EpixNet-xAuth, tests/registration-cost.test.cjs) computes
// commitments in the browser and pins the same vector.
func TestComputeNameCommitment_SharedVector(t *testing.T) {
	owner := bytes.Repeat([]byte{0x11}, 20)
	secret := bytes.Repeat([]byte{0x22}, 32)
	require.Equal(t,
		"9d2011961c4d9eec71e3b4500fe9dd7169c0685b318b42d333722d699c3f851d",
		hex.EncodeToString(types.ComputeNameCommitment("alice", "epix", owner, secret)),
	)
}

// The same key, statement and signature are asserted on the EpixNet side
// (epix-crypt, xid_link_proof_matches_the_chain_vector): EpixNet's sign makes
// exactly this signature, and the chain accepts it.
func TestVerifyIdentityLinkSignature_EpixNetVector(t *testing.T) {
	const (
		identity = "epix10n4u87k4fs8dwnd36ll5kwycr5lhwte8srtkj3"
		owner    = "epix1dashanwfts3qcflekhmkvcz66ss4kxz2tr2k6g"
		sigB64   = "HGlPZMMYIp50Hax6QM7Cac73ulb8wRdVjKPleavVHkRsUvwib898GFahjpqKgln1osTlwf/vqITVdIlihsngOrg="
	)
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	require.NoError(t, err)
	require.NoError(t, types.VerifyIdentityLinkSignature("epix_1916-1", "alice", "epix", owner, identity, sig))

	key, err := crypto.HexToECDSA("11b913374fe145476b2798a4f6b88753c6228d8ea950f905723bcdbb343df0e7")
	require.NoError(t, err)
	got := xidtestutil.TestIdentity{Key: key}.SignMessage(types.IdentityLinkStatement("epix_1916-1", "alice", "epix", owner, identity))
	require.Equal(t, sigB64, base64.StdEncoding.EncodeToString(got))
}
