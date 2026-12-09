package keeper_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/xid/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
)

// A write's gas must not depend on how many validators had already signed the
// digest it replaces. A wallet estimates gas against the last committed state;
// right after a digest change the next block adds about two attestation
// entries per validator, so a write that paid to clear them used more gas
// than estimated and ran out of gas (seen in the lab, and on mainnet with 21
// validators it would be about 100k gas).
func TestUpdateDomainInTreeGasDoesNotDependOnAttestations(t *testing.T) {
	gasFor := func(attestations int) uint64 {
		ctx, k, _ := newTreeResetKeeper(t, "aaa", "bbb", "ccc")
		digest, found := k.GetStateDigest(ctx)
		require.True(t, found)
		for i := 0; i < attestations; i++ {
			k.SetAttestation(ctx, types.Attestation{ValidatorAddr: fmt.Sprintf("val%03d", i), Digest: digest.Digest, Signature: "sig", Height: 1})
		}
		k.SetProfileRecord(ctx, "epix", "bbb", types.Profile{Bio: "hi"})
		ctx = ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
		k.UpdateDomainInTree(ctx, "epix", "bbb")
		require.Empty(t, k.GetAttestations(ctx, digest.Digest), "the replaced digest's attestations are still cleared")
		return ctx.GasMeter().GasConsumed()
	}
	none := gasFor(0)
	require.Equal(t, none, gasFor(2))
	require.Equal(t, none, gasFor(42))
}

// A write that stores the same data again does not change the digest, so the
// attestations of that digest must stay. They used to be cleared on every
// write: one identical profile update per block was enough to keep the
// current digest from ever showing as finalized.
func TestUpdateDomainInTreeKeepsAttestationsWhenTheDigestIsUnchanged(t *testing.T) {
	ctx, k, owner := newTreeResetKeeper(t, "aaa", "bbb", "ccc")

	msg := &types.MsgUpdateProfile{Owner: owner.String(), Name: "bbb", Tld: "epix", Profile: types.Profile{Avatar: "ipfs://avatar", Bio: "hi"}}
	_, err := k.UpdateProfile(ctx, msg)
	require.NoError(t, err)
	before, found := k.GetStateDigest(ctx)
	require.True(t, found)

	// What the start of a block records for the current digest.
	k.RecordSignedAttestation(ctx, types.Attestation{
		ValidatorAddr: "epixvalcons1signer", ValidatorConsAddr: "epixvalcons1signer",
		Digest: before.Digest, Signature: "aabb", Height: 10, VotingPower: 100,
	})
	k.SetDigestBlockTime(ctx, before.Digest, 1786934336)
	k.SetAttestation(ctx, types.Attestation{ValidatorAddr: "epix1validator", Digest: before.Digest, Signature: "auto:consensus", Height: 11})
	k.IncrementAttestationCount(ctx, before.Digest)

	// The same profile again.
	_, err = k.UpdateProfile(ctx, msg)
	require.NoError(t, err)
	after, found := k.GetStateDigest(ctx)
	require.True(t, found)
	require.Equal(t, before.Digest, after.Digest)

	require.Len(t, k.GetAttestations(ctx, after.Digest), 2)
	require.Equal(t, uint64(1), k.GetAttestationCount(ctx, after.Digest))
	blockTime, ok := k.GetDigestBlockTime(ctx, after.Digest)
	require.True(t, ok)
	require.Equal(t, int64(1786934336), blockTime)

	// A write that changes the data still replaces the digest and clears them.
	msg.Profile.Bio = "changed"
	_, err = k.UpdateProfile(ctx, msg)
	require.NoError(t, err)
	changed, found := k.GetStateDigest(ctx)
	require.True(t, found)
	require.NotEqual(t, before.Digest, changed.Digest)
	require.Empty(t, k.GetAttestations(ctx, before.Digest))
	require.Zero(t, k.GetAttestationCount(ctx, before.Digest))
	_, ok = k.GetDigestBlockTime(ctx, before.Digest)
	require.False(t, ok)
}
