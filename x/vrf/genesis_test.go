package vrf_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	"github.com/cosmos/evm/x/vrf"
	"github.com/cosmos/evm/x/vrf/keeper"
	"github.com/cosmos/evm/x/vrf/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

func setupKeeper(t *testing.T) (keeper.Keeper, storetypes.StoreKey, testutil.TestContext) { //nolint:unparam // test helper returns the key for symmetry with other setups
	t.Helper()
	encCfg := moduletestutil.MakeTestEncodingConfig()
	key := storetypes.NewKVStoreKey(types.StoreKey)
	testCtx := testutil.DefaultContextWithDB(t, key, storetypes.NewTransientStoreKey("transient_test"))
	k := keeper.NewKeeper(
		encCfg.Codec,
		key,
		authtypes.NewModuleAddress("gov").String(),
	)
	return k, key, testCtx
}

func TestInitGenesis_Default(t *testing.T) {
	k, _, testCtx := setupKeeper(t)
	ctx := testCtx.Ctx

	vrf.InitGenesis(ctx, k, types.DefaultGenesisState())

	params := k.GetParams(ctx)
	require.Equal(t, types.DefaultParams(), params)

	_, found := k.GetLatestBeacon(ctx)
	require.False(t, found)
}

func TestInitGenesis_WithBeacons(t *testing.T) {
	k, _, testCtx := setupKeeper(t)
	// the chain starts above every beacon in the genesis state
	ctx := testCtx.Ctx.WithBlockHeight(1000)

	beacon64 := strings.Repeat("ab", 32)
	gs := &types.GenesisState{
		Params: types.DefaultParams(),
		Beacons: []types.RandomBeacon{
			{Height: 10, Beacon: beacon64, Proposer: "val1", Timestamp: 100},
			{Height: 20, Beacon: beacon64, Proposer: "val2", Timestamp: 200},
			{Height: 30, Beacon: beacon64, Proposer: "val3", Timestamp: 300},
		},
	}
	vrf.InitGenesis(ctx, k, gs)

	// All beacons should be retrievable
	for _, h := range []uint64{10, 20, 30} {
		_, found := k.GetBeaconByHeight(ctx, h)
		require.True(t, found, "beacon at height %d should exist", h)
	}

	// Latest height should be the max
	height, found := k.GetLatestHeight(ctx)
	require.True(t, found)
	require.Equal(t, uint64(30), height)
}

func TestInitGenesis_UnsortedBeacons(t *testing.T) {
	k, _, testCtx := setupKeeper(t)
	// the chain starts above every beacon in the genesis state
	ctx := testCtx.Ctx.WithBlockHeight(1000)

	beacon64 := strings.Repeat("ab", 32)
	gs := &types.GenesisState{
		Params: types.DefaultParams(),
		Beacons: []types.RandomBeacon{
			{Height: 30, Beacon: beacon64, Proposer: "val3", Timestamp: 300},
			{Height: 10, Beacon: beacon64, Proposer: "val1", Timestamp: 100},
			{Height: 20, Beacon: beacon64, Proposer: "val2", Timestamp: 200},
		},
	}
	vrf.InitGenesis(ctx, k, gs)

	// Latest height should still be 30 (the max, not last in slice)
	height, found := k.GetLatestHeight(ctx)
	require.True(t, found)
	require.Equal(t, uint64(30), height)
}

func TestInitGenesis_InvalidPanics(t *testing.T) {
	k, _, testCtx := setupKeeper(t)
	ctx := testCtx.Ctx

	gs := &types.GenesisState{
		Params:  types.Params{Enabled: true, LookbackBlocks: 0},
		Beacons: []types.RandomBeacon{},
	}

	require.Panics(t, func() {
		vrf.InitGenesis(ctx, k, gs)
	})
}

func TestExportGenesis(t *testing.T) {
	k, _, testCtx := setupKeeper(t)
	// the chain starts above every beacon in the genesis state
	ctx := testCtx.Ctx.WithBlockHeight(1000)

	beacon64 := strings.Repeat("cd", 32)
	gs := &types.GenesisState{
		Params: types.Params{Enabled: false, LookbackBlocks: 128},
		Beacons: []types.RandomBeacon{
			{Height: 5, Beacon: beacon64, Proposer: "val1", Timestamp: 50},
			{Height: 15, Beacon: beacon64, Proposer: "val2", Timestamp: 150},
		},
	}
	vrf.InitGenesis(ctx, k, gs)

	exported := vrf.ExportGenesis(ctx, k)
	require.Equal(t, false, exported.Params.Enabled)
	require.Equal(t, uint64(128), exported.Params.LookbackBlocks)
	require.Len(t, exported.Beacons, 2)
	// Should be ascending order from IterateBeacons
	require.Equal(t, uint64(5), exported.Beacons[0].Height)
	require.Equal(t, uint64(15), exported.Beacons[1].Height)
}

func TestExportGenesis_Empty(t *testing.T) {
	k, _, testCtx := setupKeeper(t)
	ctx := testCtx.Ctx

	vrf.InitGenesis(ctx, k, types.DefaultGenesisState())

	exported := vrf.ExportGenesis(ctx, k)
	require.Equal(t, types.DefaultParams().Enabled, exported.Params.Enabled)
	require.Equal(t, types.DefaultParams().LookbackBlocks, exported.Params.LookbackBlocks)
	require.Empty(t, exported.Beacons)
}

func TestInitExportRoundTrip(t *testing.T) {
	k, _, testCtx := setupKeeper(t)
	// the chain starts above every beacon in the genesis state
	ctx := testCtx.Ctx.WithBlockHeight(1000)

	beacon64 := strings.Repeat("ef", 32)
	original := &types.GenesisState{
		Params: types.Params{Enabled: true, LookbackBlocks: 64},
		Beacons: []types.RandomBeacon{
			{Height: 100, Beacon: beacon64, Proposer: "valA", Timestamp: 1000},
			{Height: 200, Beacon: beacon64, Proposer: "valB", Timestamp: 2000},
		},
	}
	vrf.InitGenesis(ctx, k, original)

	exported := vrf.ExportGenesis(ctx, k)

	require.Equal(t, original.Params.Enabled, exported.Params.Enabled)
	require.Equal(t, original.Params.LookbackBlocks, exported.Params.LookbackBlocks)
	require.Len(t, exported.Beacons, len(original.Beacons))
	require.Equal(t, uint64(100), exported.Beacons[0].Height)
	require.Equal(t, uint64(200), exported.Beacons[1].Height)
}

// exportAtHeight runs a chain for 300 blocks up to lastHeight and returns its
// exported genesis state: the last 257 beacons.
func exportAtHeight(t *testing.T, lastHeight int64) *types.GenesisState {
	t.Helper()
	k, _, testCtx := setupKeeper(t)
	ctx := testCtx.Ctx
	vrf.InitGenesis(ctx, k, types.DefaultGenesisState())
	for h := lastHeight - 300; h <= lastHeight; h++ {
		blockCtx := ctx.
			WithBlockHeader(cmtproto.Header{Height: h, Time: time.Unix(h, 0)}).
			WithHeaderHash([]byte{byte(h), byte(h >> 8), byte(h >> 16)}) //nolint:gosec // G115: the low bytes are what is wanted
		require.NoError(t, k.EndBlock(blockCtx))
	}
	exported := vrf.ExportGenesis(ctx, k)
	require.Len(t, exported.Beacons, 257)
	require.Equal(t, uint64(lastHeight-256), exported.Beacons[0].Height) //nolint:gosec // G115
	require.Equal(t, uint64(lastHeight), exported.Beacons[256].Height)   //nolint:gosec // G115
	require.NoError(t, exported.Validate())
	return exported
}

// A chain exported at a high height and started again at height 1 must not
// keep the old beacons: their heights are in the future of the new chain.
func TestInitGenesis_RestartAtHeightOneDropsBeacons(t *testing.T) {
	const lastHeight = int64(5_000_000)
	exported := exportAtHeight(t, lastHeight)

	k, _, testCtx := setupKeeper(t)
	// InitChain with initial_height 1 runs InitGenesis at block height 0.
	ctx := testCtx.Ctx.WithBlockHeight(0)
	vrf.InitGenesis(ctx, k, exported)

	_, found := k.GetLatestHeight(ctx)
	require.False(t, found, "no latest height before the first block")
	_, found = k.GetLatestBeacon(ctx)
	require.False(t, found)
	require.Empty(t, vrf.ExportGenesis(ctx, k).Beacons)
	require.Equal(t, exported.Params, k.GetParams(ctx), "params are still imported")

	// The new chain builds its own beacons from height 1.
	for h := int64(1); h <= 5; h++ {
		blockCtx := ctx.
			WithBlockHeader(cmtproto.Header{Height: h, Time: time.Unix(h, 0)}).
			WithHeaderHash([]byte{byte(h), 0x99})
		require.NoError(t, k.EndBlock(blockCtx))
	}
	latest, found := k.GetLatestBeacon(ctx)
	require.True(t, found)
	require.Equal(t, uint64(5), latest.Height)
	for _, old := range exported.Beacons {
		_, found := k.GetBeaconByHeight(ctx, old.Height)
		require.False(t, found, "old beacon at future height %d must not be readable", old.Height)
	}
}

// A normal export continues at the next height and keeps every beacon.
func TestInitGenesis_RestartAtNextHeightKeepsBeacons(t *testing.T) {
	const lastHeight = int64(5_000_000)
	exported := exportAtHeight(t, lastHeight)

	k, _, testCtx := setupKeeper(t)
	// InitChain with initial_height above 1 runs InitGenesis at that height.
	ctx := testCtx.Ctx.WithBlockHeight(lastHeight + 1)
	vrf.InitGenesis(ctx, k, exported)

	require.Equal(t, exported.Beacons, vrf.ExportGenesis(ctx, k).Beacons)
	latest, found := k.GetLatestBeacon(ctx)
	require.True(t, found)
	require.Equal(t, exported.Beacons[256], latest)
}

// Only the beacons at or above the start height are dropped, and the latest
// height points at the highest beacon that was kept.
func TestInitGenesis_DropsOnlyBeaconsAtOrAboveStartHeight(t *testing.T) {
	k, _, testCtx := setupKeeper(t)
	ctx := testCtx.Ctx.WithBlockHeight(20)

	beacon64 := strings.Repeat("ab", 32)
	gs := &types.GenesisState{
		Params: types.DefaultParams(),
		Beacons: []types.RandomBeacon{
			{Height: 30, Beacon: beacon64},
			{Height: 19, Beacon: beacon64},
			{Height: 20, Beacon: beacon64},
			{Height: 10, Beacon: beacon64},
		},
	}
	vrf.InitGenesis(ctx, k, gs)

	for height, want := range map[uint64]bool{10: true, 19: true, 20: false, 30: false} {
		_, found := k.GetBeaconByHeight(ctx, height)
		require.Equal(t, want, found, "beacon at height %d", height)
	}
	latest, found := k.GetLatestHeight(ctx)
	require.True(t, found)
	require.Equal(t, uint64(19), latest)
}
