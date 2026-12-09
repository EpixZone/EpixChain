package vrf

import (
	"github.com/cosmos/evm/x/vrf/keeper"
	"github.com/cosmos/evm/x/vrf/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// InitGenesis initializes the vrf module's state from a provided genesis state.
func InitGenesis(ctx sdk.Context, k keeper.Keeper, genState *types.GenesisState) {
	if err := genState.Validate(); err != nil {
		panic(err)
	}

	if err := k.SetParams(ctx, genState.Params); err != nil {
		panic(err)
	}

	// A beacon belongs to a block that already exists, so only beacons below
	// the height the chain starts at are restored. A genesis file exported at
	// one height and started at a lower one (a zero-height export, or an
	// initial_height that was edited down) carries beacons at heights the new
	// chain has not produced yet. Loading those would serve old, public values
	// as the beacons of future blocks, so they are dropped.
	//
	// InitChain runs with block height 0 when initial_height is 1 and with
	// initial_height otherwise.
	startHeight := uint64(1)
	if h := ctx.BlockHeight(); h > 1 {
		startHeight = uint64(h) //nolint:gosec // G115
	}

	var (
		maxHeight uint64
		restored  int
	)
	for _, beacon := range genState.Beacons {
		if beacon.Height >= startHeight {
			continue
		}
		k.SetBeacon(ctx, beacon)
		restored++
		if beacon.Height > maxHeight {
			maxHeight = beacon.Height
		}
	}

	// Set latest height to the highest restored beacon
	if restored > 0 {
		k.SetLatestHeight(ctx, maxHeight)
	}

	if dropped := len(genState.Beacons) - restored; dropped > 0 {
		k.Logger(ctx).Info(
			"dropped genesis beacons at or above the start height",
			"dropped", dropped,
			"restored", restored,
			"start_height", startHeight,
		)
	}
}

// ExportGenesis returns the vrf module's exported genesis state.
func ExportGenesis(ctx sdk.Context, k keeper.Keeper) *types.GenesisState {
	params := k.GetParams(ctx)

	var beacons []types.RandomBeacon
	k.IterateBeacons(ctx, func(beacon types.RandomBeacon) bool {
		beacons = append(beacons, beacon)
		return false
	})

	return &types.GenesisState{
		Params:  params,
		Beacons: beacons,
	}
}
