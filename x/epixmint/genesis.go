package epixmint

import (
	"github.com/cosmos/evm/x/epixmint/keeper"
	"github.com/cosmos/evm/x/epixmint/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// InitGenesis initializes the epixmint module's state from a provided genesis
// state.
func InitGenesis(ctx sdk.Context, keeper keeper.Keeper, genState *types.GenesisState) {
	// Ensure epixmint module account is set
	if addr := keeper.GetModuleAddress(types.ModuleName); addr == nil {
		panic("the epixmint module account has not been set")
	}

	// Ensure distribution module account is set (needed for staking rewards)
	if addr := keeper.GetModuleAddress("distribution"); addr == nil {
		panic("the distribution module account has not been set")
	}

	// Set the parameters
	if err := keeper.SetParams(ctx, genState.Params); err != nil {
		panic(err)
	}

	// Anchor the emission schedule at the first block of this chain when the
	// genesis says where on the schedule that block is. Without it the
	// position is counted from height 0.
	years, set, err := genState.GetEmissionPosition()
	if err != nil {
		panic(err)
	}
	if set {
		keeper.SetEmissionAnchor(ctx, types.EmissionAnchor{
			Height:       firstBlockHeight(ctx),
			YearsElapsed: years,
		})
	}
}

// firstBlockHeight returns the height of the first block of a chain during
// InitChain. The InitChain context has height 0 when the initial height is 1
// (or unset) and the initial height itself when that is above 1.
func firstBlockHeight(ctx sdk.Context) int64 {
	if ctx.BlockHeight() > 1 {
		return ctx.BlockHeight()
	}
	return 1
}

// ExportGenesis returns the epixmint module's exported genesis.
//
// The export is taken at the last committed height. It records the position
// on the emission schedule of the block after it, which is the first block of
// a chain started from the export.
func ExportGenesis(ctx sdk.Context, keeper keeper.Keeper) *types.GenesisState {
	params := keeper.GetParams(ctx)

	genState := &types.GenesisState{
		Params: params,
	}

	// A keeper without params has no schedule to export.
	if params.BlockTimeSeconds != 0 {
		genState.EmissionYearsElapsed = keeper.EmissionYearsElapsed(ctx, ctx.BlockHeight()+1).String()
	}

	return genState
}
