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
