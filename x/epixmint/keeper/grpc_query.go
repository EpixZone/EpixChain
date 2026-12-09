package keeper

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/cosmos/evm/x/epixmint/types"

	"cosmossdk.io/math"
)

var _ types.QueryServer = Keeper{}

// Params returns the total set of epixmint parameters.
func (k Keeper) Params(c context.Context, req *types.QueryParamsRequest) (*types.QueryParamsResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	params := k.GetParams(c)

	return &types.QueryParamsResponse{Params: params}, nil
}

// currentAnnualEmission returns the annual emission the chain is really
// minting at: the schedule rate, limited to the room left under max supply.
// It is zero once the supply has reached max supply, because the BeginBlocker
// mints nothing then.
func (k Keeper) currentAnnualEmission(ctx context.Context, params types.Params, currentSupply math.Int) math.Int {
	if currentSupply.GTE(params.MaxSupply) {
		return math.ZeroInt()
	}

	return math.MinInt(k.calculateCurrentAnnualEmissionRate(ctx, params), params.MaxSupply.Sub(currentSupply))
}

// Inflation returns the current inflation rate based on the current supply and annual mint amount.
// The rate is a fraction of the supply: 0.25 means 25% per year.
func (k Keeper) Inflation(c context.Context, req *types.QueryInflationRequest) (*types.QueryInflationResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	params := k.GetParams(c)
	currentSupply := k.bankKeeper.GetSupply(c, params.MintDenom)

	// Calculate inflation rate as: current_annual_mint_amount / current_supply
	// If current supply is zero, return zero inflation
	var inflationRate math.LegacyDec
	if currentSupply.Amount.IsZero() {
		inflationRate = math.LegacyZeroDec()
	} else {
		// Get current annual emission rate, limited by the supply cap
		currentAnnualMintAmount := k.currentAnnualEmission(c, params, currentSupply.Amount)
		// Convert annual mint amount to LegacyDec for division
		annualMintDec := math.LegacyNewDecFromInt(currentAnnualMintAmount)
		currentSupplyDec := math.LegacyNewDecFromInt(currentSupply.Amount)
		inflationRate = annualMintDec.Quo(currentSupplyDec)
	}

	return &types.QueryInflationResponse{
		Inflation: inflationRate,
	}, nil
}

// AnnualProvisions returns the current annual provisions: the annual emission
// rate of the schedule at this height, limited to the room left under max
// supply.
func (k Keeper) AnnualProvisions(c context.Context, req *types.QueryAnnualProvisionsRequest) (*types.QueryAnnualProvisionsResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	params := k.GetParams(c)
	currentSupply := k.bankKeeper.GetSupply(c, params.MintDenom)

	// Get current annual emission rate, limited by the supply cap
	currentAnnualProvisions := k.currentAnnualEmission(c, params, currentSupply.Amount)

	return &types.QueryAnnualProvisionsResponse{
		AnnualProvisions: currentAnnualProvisions,
	}, nil
}

// CurrentSupply returns the current total supply of the mint denomination.
func (k Keeper) CurrentSupply(c context.Context, req *types.QueryCurrentSupplyRequest) (*types.QueryCurrentSupplyResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	params := k.GetParams(c)
	currentSupply := k.bankKeeper.GetSupply(c, params.MintDenom)

	return &types.QueryCurrentSupplyResponse{
		CurrentSupply: currentSupply.Amount,
	}, nil
}

// MaxSupply returns the ceiling on the total supply of the mint denomination.
func (k Keeper) MaxSupply(c context.Context, req *types.QueryMaxSupplyRequest) (*types.QueryMaxSupplyResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	params := k.GetParams(c)

	return &types.QueryMaxSupplyResponse{
		MaxSupply: params.MaxSupply,
	}, nil
}

// SupplyOf returns the supply of a specific denomination.
func (k Keeper) SupplyOf(c context.Context, req *types.QuerySupplyOfRequest) (*types.QuerySupplyOfResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	if req.Denom == "" {
		return nil, status.Error(codes.InvalidArgument, "denom cannot be empty")
	}

	params := k.GetParams(c)

	// Get the supply of the mint denomination (aepix)
	mintDenomSupply := k.bankKeeper.GetSupply(c, params.MintDenom)

	switch req.Denom {
	case "aepix":
		// Return the raw supply in aepix (base denomination)
		return &types.QuerySupplyOfResponse{
			Supply: mintDenomSupply.Amount,
		}, nil
	case "epix":
		// Convert from aepix to epix (divide by 10^18)
		// Note: This returns the supply expressed in EPIX units as an integer
		// The fractional part is truncated (e.g., 1.7 EPIX becomes 1)
		// This follows Cosmos SDK conventions where supply is always an integer
		conversionFactor := math.NewInt(1000000000000000000) // 10^18
		epixSupply := mintDenomSupply.Amount.Quo(conversionFactor)
		return &types.QuerySupplyOfResponse{
			Supply: epixSupply,
		}, nil
	default:
		return nil, status.Errorf(codes.InvalidArgument, "unsupported denomination: %s. Supported denominations are 'aepix' and 'epix'", req.Denom)
	}
}
