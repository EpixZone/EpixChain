package keeper_test

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/xid/keeper"
	"github.com/cosmos/evm/x/xid/types"

	"cosmossdk.io/math"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

func newTreeResetKeeper(t *testing.T, names ...string) (sdk.Context, keeper.Keeper, sdk.AccAddress) {
	t.Helper()
	encCfg := moduletestutil.MakeTestEncodingConfig()
	key := storetypes.NewKVStoreKey(types.StoreKey)
	tc := testutil.DefaultContextWithDB(t, key, storetypes.NewTransientStoreKey("transient_tree_reset"))
	k := keeper.NewKeeper(encCfg.Codec, key, authtypes.NewModuleAddress("gov").String(), noopBank{}, nil, nil)
	k.SetTLDConfig(tc.Ctx, types.TLDConfig{Tld: "epix", Enabled: true, PriceTiers: []types.PriceTier{{MaxLength: 64, Price: math.NewInt(1)}}})
	owner := sdk.AccAddress([]byte("owner_______________"))
	for _, n := range names {
		require.NoError(t, k.RegisterNameRecord(tc.Ctx, owner, "epix", n))
	}
	k.RecomputeAndStoreStateDigest(tc.Ctx)
	return tc.Ctx, k, owner
}

// requireProvable checks that a name's proof matches its record and folds up
// to the stored digest, the way EpixNet verifies it.
func requireProvable(t *testing.T, ctx sdk.Context, k keeper.Keeper, name string) {
	t.Helper()
	res, err := k.ResolveWithProof(ctx, &types.QueryResolveWithProofRequest{Name: name, Tld: "epix"})
	require.NoError(t, err, name)
	pre, err := hex.DecodeString(res.LeafPreimage)
	require.NoError(t, err)
	leaf := sha256.Sum256(pre)
	require.Equal(t, hex.EncodeToString(leaf[:]), res.Proof.LeafHash, "leaf of %s does not match its record", name)

	node := leaf[:]
	idx := res.Proof.LeafIndex
	for _, siblingHex := range res.Proof.Siblings {
		sibling, err := hex.DecodeString(siblingHex)
		require.NoError(t, err)
		var pair []byte
		if idx%2 == 0 {
			pair = append(append(pair, node...), sibling...)
		} else {
			pair = append(append(pair, sibling...), node...)
		}
		sum := sha256.Sum256(pair)
		node = sum[:]
		idx /= 2
	}
	digest, found := k.GetStateDigest(ctx)
	require.True(t, found)
	require.Equal(t, digest.Digest, hex.EncodeToString(node), "proof of %s does not reach the digest", name)
}

func requireCountsMatch(t *testing.T, ctx sdk.Context, k keeper.Keeper) {
	t.Helper()
	digest, found := k.GetStateDigest(ctx)
	require.True(t, found)
	stats, err := k.GetStats(ctx, &types.QueryGetStatsRequest{})
	require.NoError(t, err)
	require.Equal(t, stats.TotalNames, digest.NumNames)
}

// The v0.7.5 Msg server gave a tree leaf to the name as typed ("Alice") while
// the record was stored as "alice". A precompile write used to rebuild the
// whole tree and hide this. From v0.7.6 writes are incremental, so the
// upgrade resets and rebuilds the tree once. The reset must make every name
// provable again, drop the stray leaf index, fix the name count, and clear the
// attestations of the replaced digest.
func TestResetAndRebuildTreeRepairsMixedCaseLeaves(t *testing.T) {
	ctx, k, owner := newTreeResetKeeper(t, "aaa", "bbb", "ccc")

	// What v0.7.5 MsgRegisterName{Name: "Alice", Tld: "EPIX"} did.
	require.NoError(t, k.RegisterNameRecord(ctx, owner, "EPIX", "Alice"))
	k.UpdateDomainInTree(ctx, "EPIX", "Alice")
	// A later normalized write on the same name adds a second leaf.
	k.SetProfileRecord(ctx, "epix", "alice", types.Profile{Bio: "hi"})
	k.UpdateDomainInTree(ctx, "epix", "alice")

	damaged, found := k.GetStateDigest(ctx)
	require.True(t, found)
	stats, err := k.GetStats(ctx, &types.QueryGetStatsRequest{})
	require.NoError(t, err)
	require.NotEqual(t, stats.TotalNames, damaged.NumNames, "the test should start from a drifted count")
	k.SetAttestation(ctx, types.Attestation{ValidatorAddr: "val1", Digest: damaged.Digest, Signature: "sig", Height: 1})
	require.Len(t, k.GetAttestations(ctx, damaged.Digest), 1)

	oldDigest, newDigest := k.ResetAndRebuildTree(ctx)
	require.Equal(t, damaged.Digest, oldDigest)
	require.NotEqual(t, oldDigest, newDigest)

	for _, n := range []string{"aaa", "alice", "bbb", "ccc"} {
		requireProvable(t, ctx, k, n)
	}
	requireCountsMatch(t, ctx, k)
	_, found = k.GetLeafIndex(ctx, "EPIX", "Alice")
	require.False(t, found, "the stray mixed-case leaf index should be gone")
	require.Empty(t, k.GetAttestations(ctx, oldDigest))

	// The record itself is untouched.
	record, found := k.GetNameRecord(ctx, "epix", "alice")
	require.True(t, found)
	require.Equal(t, owner.String(), record.Owner)
	profile, found := k.GetProfileRecord(ctx, "epix", "alice")
	require.True(t, found)
	require.Equal(t, "hi", profile.Bio)

	// Incremental writes keep working on the rebuilt tree.
	require.NoError(t, k.RegisterNameRecord(ctx, owner, "epix", "zed"))
	k.UpdateDomainInTree(ctx, "epix", "zed")
	for _, n := range []string{"aaa", "alice", "bbb", "ccc", "zed"} {
		requireProvable(t, ctx, k, n)
	}
	requireCountsMatch(t, ctx, k)
}

// On a tree that is already a clean rebuild (mainnet when no mixed-case Msg
// write happened), the reset gives the same digest and keeps its
// attestations, so finality is not interrupted at the upgrade.
func TestResetAndRebuildTreeKeepsACleanTree(t *testing.T) {
	ctx, k, _ := newTreeResetKeeper(t, "aaa", "bbb", "ccc", "ddd", "eee")
	before, found := k.GetStateDigest(ctx)
	require.True(t, found)
	k.SetAttestation(ctx, types.Attestation{ValidatorAddr: "val1", Digest: before.Digest, Signature: "sig", Height: 1})

	oldDigest, newDigest := k.ResetAndRebuildTree(ctx)
	require.Equal(t, before.Digest, oldDigest)
	require.Equal(t, oldDigest, newDigest)
	require.Len(t, k.GetAttestations(ctx, newDigest), 1)
	for _, n := range []string{"aaa", "bbb", "ccc", "ddd", "eee"} {
		requireProvable(t, ctx, k, n)
	}
	requireCountsMatch(t, ctx, k)
}
