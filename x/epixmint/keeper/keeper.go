package keeper

import (
	"context"

	"github.com/cosmos/evm/x/epixmint/types"

	"cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/codec"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// Keeper of the epixmint store
type Keeper struct {
	cdc      codec.BinaryCodec
	storeKey storetypes.StoreKey

	bankKeeper         types.BankKeeper
	accountKeeper      types.AccountKeeper
	distributionKeeper types.DistributionKeeper
	stakingKeeper      types.StakingKeeper

	// the address capable of executing a MsgUpdateParams message. Typically, this
	// should be the x/gov module account.
	authority string
}

// NewKeeper creates a new epixmint Keeper instance
func NewKeeper(
	cdc codec.BinaryCodec,
	key storetypes.StoreKey,
	bankKeeper types.BankKeeper,
	accountKeeper types.AccountKeeper,
	distributionKeeper types.DistributionKeeper,
	stakingKeeper types.StakingKeeper,
	authority string,
) Keeper {
	return Keeper{
		cdc:                cdc,
		storeKey:           key,
		bankKeeper:         bankKeeper,
		accountKeeper:      accountKeeper,
		distributionKeeper: distributionKeeper,
		stakingKeeper:      stakingKeeper,
		authority:          authority,
	}
}

// GetAuthority returns the x/epixmint module's authority.
func (k Keeper) GetAuthority() string {
	return k.authority
}

// GetModuleAddress returns the address of the specified module account.
func (k Keeper) GetModuleAddress(moduleName string) sdk.AccAddress {
	return k.accountKeeper.GetModuleAddress(moduleName)
}

// GetParams returns the total set of epixmint parameters.
func (k Keeper) GetParams(ctx context.Context) (params types.Params) {
	store := k.storeService(ctx)
	bz := store.Get(types.ParamsKey)
	if bz == nil {
		return params
	}

	k.cdc.MustUnmarshal(bz, &params)
	return params
}

// SetParams sets the total set of epixmint parameters.
//
// When it changes block_time_seconds on a chain that already has params, it
// first stores an emission anchor for the current height. The number of
// blocks per year changes with the block time, and without the anchor the
// position on the emission schedule, which is counted in blocks, would be
// read with the new block count and the chain would jump to another point of
// the decay curve.
func (k Keeper) SetParams(ctx context.Context, params types.Params) error {
	if err := params.Validate(); err != nil {
		return err
	}

	store := k.storeService(ctx)
	if store.Has(types.ParamsKey) {
		current := k.GetParams(ctx)
		if current.BlockTimeSeconds != 0 && current.BlockTimeSeconds != params.BlockTimeSeconds {
			height := sdk.UnwrapSDKContext(ctx).BlockHeight()
			k.SetEmissionAnchor(ctx, types.EmissionAnchor{
				Height:       height,
				YearsElapsed: emissionYearsElapsed(k.emissionAnchor(ctx), current.BlockTimeSeconds, height),
			})
		}
	}

	bz := k.cdc.MustMarshal(&params)
	store.Set(types.ParamsKey, bz)

	return nil
}

// GetEmissionAnchor returns the stored emission anchor. found is false on a
// chain that has never changed block_time_seconds and was not started from a
// genesis with emission_years_elapsed.
func (k Keeper) GetEmissionAnchor(ctx context.Context) (anchor types.EmissionAnchor, found bool) {
	bz := k.storeService(ctx).Get(types.EmissionAnchorKey)
	if bz == nil {
		return anchor, false
	}

	k.cdc.MustUnmarshal(bz, &anchor)
	return anchor, true
}

// SetEmissionAnchor stores the emission anchor.
func (k Keeper) SetEmissionAnchor(ctx context.Context, anchor types.EmissionAnchor) {
	k.storeService(ctx).Set(types.EmissionAnchorKey, k.cdc.MustMarshal(&anchor))
}

// emissionAnchor returns the stored emission anchor, or the anchor every
// chain starts with: zero years elapsed at height 0. With that anchor the
// position of a block is its height divided by the blocks per year.
func (k Keeper) emissionAnchor(ctx context.Context) types.EmissionAnchor {
	if anchor, found := k.GetEmissionAnchor(ctx); found {
		return anchor
	}
	return types.EmissionAnchor{Height: 0, YearsElapsed: math.LegacyZeroDec()}
}

// EmissionYearsElapsed returns the position on the emission schedule, in
// years, of the block at the given height under the current params.
func (k Keeper) EmissionYearsElapsed(ctx context.Context, height int64) math.LegacyDec {
	return emissionYearsElapsed(k.emissionAnchor(ctx), k.GetParams(ctx).BlockTimeSeconds, height)
}

// storeService returns the store service for the epixmint module.
func (k Keeper) storeService(ctx context.Context) storetypes.KVStore {
	return sdk.UnwrapSDKContext(ctx).KVStore(k.storeKey)
}

// GetMinValidatorSelfDelegation returns the minimum self-delegation required to create a validator.
func (k Keeper) GetMinValidatorSelfDelegation(ctx context.Context) math.Int {
	params := k.GetParams(ctx)
	return params.MinValidatorSelfDelegation
}
