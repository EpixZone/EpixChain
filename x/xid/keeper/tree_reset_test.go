package keeper_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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
	// Height 1, so a test can commit to a registration in the block before.
	ctx := tc.Ctx.WithBlockHeight(1)
	k := keeper.NewKeeper(encCfg.Codec, key, authtypes.NewModuleAddress("gov").String(), noopBank{}, nil, nil)
	k.SetTLDConfig(ctx, types.TLDConfig{Tld: "epix", Enabled: true, PriceTiers: []types.PriceTier{{MaxLength: 64, Price: math.NewInt(1)}}})
	owner := sdk.AccAddress([]byte("owner_______________"))
	for _, n := range names {
		_, err := k.RegisterNameRecord(ctx, owner, "epix", n)
		require.NoError(t, err)
	}
	k.RecomputeAndStoreStateDigest(ctx)
	return ctx, k, owner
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
	_, err := k.RegisterNameRecord(ctx, owner, "EPIX", "Alice")
	require.NoError(t, err)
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
	_, err = k.RegisterNameRecord(ctx, owner, "epix", "zed")
	require.NoError(t, err)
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

// attestDigest records what one block writes for the current digest: the
// consensus entry and count from BeginBlock, and the signed entry and block
// time from PreBlocker.
func attestDigest(ctx sdk.Context, k keeper.Keeper, digest string, validators int, blockTime int64) {
	for i := 0; i < validators; i++ {
		k.SetAttestation(ctx, types.Attestation{ValidatorAddr: fmt.Sprintf("epix1validator%02d", i), Digest: digest, Signature: "auto:consensus", Height: 10})
		k.IncrementAttestationCount(ctx, digest)
		valcons := fmt.Sprintf("epixvalcons1validator%02d", i)
		k.RecordSignedAttestation(ctx, types.Attestation{
			ValidatorAddr: valcons, ValidatorConsAddr: valcons, Digest: digest, Signature: "aabb", Height: 10, VotingPower: 100,
		})
	}
	k.SetDigestBlockTime(ctx, digest, blockTime)
}

// Before v0.7.6 a precompile write rebuilt the tree and stored the new digest
// without clearing the attestations of the one it replaced. Those sets stayed
// in the store for good. PruneAttestationsExcept, which the v0.7.6 upgrade
// runs, removes them and keeps the current digest's set.
func TestPruneAttestationsExceptRemovesOldDigestSets(t *testing.T) {
	ctx, k, _ := newTreeResetKeeper(t, "aaa", "bbb", "ccc")

	// Three digests in a row, each attested, moved on the way a v0.7.5
	// precompile write did it.
	var digests []string
	for i, bio := range []string{"one", "two", "three"} {
		k.SetProfileRecord(ctx, "epix", "aaa", types.Profile{Bio: bio})
		digest := k.RecomputeAndStoreStateDigest(ctx)
		attestDigest(ctx, k, digest, 3, int64(1786934336+60*i))
		digests = append(digests, digest)
	}
	current := digests[2]
	for _, digest := range digests {
		require.Len(t, k.GetAttestations(ctx, digest), 6, "nothing cleared the old sets")
	}

	deleted, more := k.PruneAttestationsExcept(ctx, current, 1000)
	require.Equal(t, 2*(6+1+1), deleted, "two old digests, each with 6 entries, a count and a block time")
	require.False(t, more)

	for _, digest := range digests[:2] {
		require.Empty(t, k.GetAttestations(ctx, digest))
		require.Zero(t, k.GetAttestationCount(ctx, digest))
		_, ok := k.GetDigestBlockTime(ctx, digest)
		require.False(t, ok)
	}
	require.Len(t, k.GetAttestations(ctx, current), 6)
	require.Equal(t, uint64(3), k.GetAttestationCount(ctx, current))
	blockTime, ok := k.GetDigestBlockTime(ctx, current)
	require.True(t, ok)
	require.Equal(t, int64(1786934336+120), blockTime)

	// Going back to an earlier state no longer finds old attestations for it.
	k.SetProfileRecord(ctx, "epix", "aaa", types.Profile{Bio: "one"})
	k.UpdateDomainInTree(ctx, "epix", "aaa")
	revived, found := k.GetStateDigest(ctx)
	require.True(t, found)
	require.Equal(t, digests[0], revived.Digest)
	require.Empty(t, k.GetAttestations(ctx, revived.Digest))

	// A second run has nothing to do.
	deleted, more = k.PruneAttestationsExcept(ctx, revived.Digest, 1000)
	require.Zero(t, deleted)
	require.False(t, more)
}

// The limit bounds the work of one call. What is over it stays, and the call
// says so. The same store and limit always delete the same keys.
func TestPruneAttestationsExceptStopsAtTheLimit(t *testing.T) {
	build := func() (sdk.Context, keeper.Keeper, []string) {
		ctx, k, _ := newTreeResetKeeper(t, "aaa", "bbb", "ccc")
		var digests []string
		for i := 0; i < 5; i++ {
			k.SetProfileRecord(ctx, "epix", "aaa", types.Profile{Bio: fmt.Sprintf("bio %d", i)})
			digest := k.RecomputeAndStoreStateDigest(ctx)
			attestDigest(ctx, k, digest, 2, 1786934336)
			digests = append(digests, digest)
		}
		return ctx, k, digests
	}
	left := func(ctx sdk.Context, k keeper.Keeper, digests []string) []int {
		var out []int
		for _, digest := range digests {
			n := len(k.GetAttestations(ctx, digest))
			if k.GetAttestationCount(ctx, digest) > 0 {
				n++
			}
			if _, ok := k.GetDigestBlockTime(ctx, digest); ok {
				n++
			}
			out = append(out, n)
		}
		return out
	}

	ctx, k, digests := build()
	current := digests[4]
	deleted, more := k.PruneAttestationsExcept(ctx, current, 10)
	require.Equal(t, 10, deleted)
	require.True(t, more)
	first := left(ctx, k, digests)
	require.Equal(t, 6, first[4], "the current digest keeps everything")

	// The same call on an identical store leaves the same keys.
	ctx2, k2, digests2 := build()
	require.Equal(t, digests, digests2)
	deleted, more = k2.PruneAttestationsExcept(ctx2, current, 10)
	require.Equal(t, 10, deleted)
	require.True(t, more)
	require.Equal(t, first, left(ctx2, k2, digests2))

	// The rest goes with another call.
	deleted, more = k.PruneAttestationsExcept(ctx, current, 1000)
	require.Equal(t, 4*6-10, deleted)
	require.False(t, more)
	require.Equal(t, []int{0, 0, 0, 0, 6}, left(ctx, k, digests))
}
