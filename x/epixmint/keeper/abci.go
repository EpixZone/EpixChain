package keeper

import (
	"context"
	"errors"
	"math/big"

	"github.com/cosmos/evm/x/epixmint/types"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// BeginBlocker mints new tokens for the previous block.
func (k Keeper) BeginBlocker(ctx context.Context) error {
	defer func() {
		if r := recover(); r != nil {
			// Log the panic but don't crash the chain
			sdkCtx := sdk.UnwrapSDKContext(ctx)
			sdkCtx.Logger().Error("panic in epixmint BeginBlocker", "error", r)
		}
	}()

	return k.MintCoins(ctx)
}

// MintCoins implements an alias call to the underlying supply keeper's
// MintCoins to be used in BeginBlocker.
func (k Keeper) MintCoins(ctx context.Context) error {
	params := k.GetParams(ctx)

	// Check if we've reached the maximum supply
	currentSupply := k.bankKeeper.GetSupply(ctx, params.MintDenom)
	if currentSupply.Amount.GTE(params.MaxSupply) {
		// Maximum supply reached, stop minting
		return nil
	}

	// Calculate tokens to mint this block using dynamic emission rate
	tokensPerBlock := k.calculateCurrentEmissionRate(ctx, params)

	// Ensure we don't exceed max supply
	if currentSupply.Amount.Add(tokensPerBlock).GT(params.MaxSupply) {
		// Only mint what's needed to reach max supply
		tokensPerBlock = params.MaxSupply.Sub(currentSupply.Amount)
	}

	// Skip minting if amount is zero or negative
	if tokensPerBlock.IsZero() || tokensPerBlock.IsNegative() {
		return nil
	}

	mintedCoin := sdk.NewCoin(params.MintDenom, tokensPerBlock)
	mintedCoins := sdk.NewCoins(mintedCoin)

	// Mint coins to the epixmint module account
	err := k.bankKeeper.MintCoins(ctx, types.ModuleName, mintedCoins)
	if err != nil {
		return err
	}

	// Distribute minted tokens according to configured rates
	err = k.distributeMintedTokens(ctx, mintedCoins, params)
	if err != nil {
		return err
	}

	// Emit mint event
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	sdkCtx.EventManager().EmitEvent(
		sdk.NewEvent(
			types.EventTypeMint,
			sdk.NewAttribute(types.AttributeKeyAmount, tokensPerBlock.String()),
		),
	)

	return nil
}

// distributeMintedTokens distributes the minted tokens according to the configured rates
func (k Keeper) distributeMintedTokens(ctx context.Context, mintedCoins sdk.Coins, params types.Params) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	// Calculate distribution amounts using both configured rates
	totalAmount := mintedCoins[0].Amount
	communityPoolAmount := params.CommunityPoolRate.MulInt(totalAmount).TruncateInt()
	stakingRewardsAmount := params.StakingRewardsRate.MulInt(totalAmount).TruncateInt()

	// Assign any truncation remainder to staking rewards to avoid rounding loss
	distributedAmount := communityPoolAmount.Add(stakingRewardsAmount)
	if distributedAmount.LT(totalAmount) {
		stakingRewardsAmount = stakingRewardsAmount.Add(totalAmount.Sub(distributedAmount))
	} else if distributedAmount.GT(totalAmount) {
		// Adjust staking rewards down if rounding caused over-distribution
		stakingRewardsAmount = totalAmount.Sub(communityPoolAmount)
	}

	// 1. Send to community pool
	if communityPoolAmount.IsPositive() {
		communityPoolCoins := sdk.NewCoins(sdk.NewCoin(params.MintDenom, communityPoolAmount))

		// Get the epixmint module address to send from
		epixmintModuleAddr := k.accountKeeper.GetModuleAddress(types.ModuleName)

		err := k.distributionKeeper.FundCommunityPool(ctx, communityPoolCoins, epixmintModuleAddr)
		if err != nil {
			return err
		}

		// Emit community pool funding event
		sdkCtx.EventManager().EmitEvent(
			sdk.NewEvent(
				types.EventTypeMint,
				sdk.NewAttribute("community_pool_amount", communityPoolAmount.String()),
			),
		)
	}

	// 2. Distribute staking rewards to validators
	if stakingRewardsAmount.IsPositive() {
		stakingRewardsCoins := sdk.NewCoins(sdk.NewCoin(params.MintDenom, stakingRewardsAmount))

		bondedValidators, totalVotingPower, err := k.getBondedValidators(ctx)
		if err != nil {
			return err
		}

		// If there are no bonded validators, route the staking share to the
		// community pool. This must happen before the transfer to the
		// distribution module below, since the epixmint module account is the
		// one still holding the coins at this point.
		if len(bondedValidators) == 0 || totalVotingPower.IsZero() {
			epixmintModuleAddr := k.accountKeeper.GetModuleAddress(types.ModuleName)
			if err := k.distributionKeeper.FundCommunityPool(ctx, stakingRewardsCoins, epixmintModuleAddr); err != nil {
				return err
			}

			sdkCtx.EventManager().EmitEvent(
				sdk.NewEvent(
					types.EventTypeMint,
					sdk.NewAttribute("staking_rewards_to_community_pool", stakingRewardsAmount.String()),
				),
			)
			return nil
		}

		// Split the staking share between the bonded validators in whole
		// coins, rounding down. Only the sum of the shares is sent to the
		// distribution module, so the rewards it owes the validators always
		// match the coins it holds. Splitting by a rounded decimal share
		// instead can credit slightly more or less than was sent.
		validatorAmounts, allocatedAmount := splitByVotingPower(stakingRewardsAmount, bondedValidators, totalVotingPower)
		remainderAmount := stakingRewardsAmount.Sub(allocatedAmount)

		if allocatedAmount.IsPositive() {
			// Send to distribution module for validator rewards
			allocatedCoins := sdk.NewCoins(sdk.NewCoin(params.MintDenom, allocatedAmount))
			err = k.bankKeeper.SendCoinsFromModuleToModule(ctx, types.ModuleName, "distribution", allocatedCoins)
			if err != nil {
				return err
			}

			// Allocate tokens to all bonded validators
			err = k.allocateTokensToValidators(ctx, bondedValidators, validatorAmounts, params.MintDenom)
			if err != nil {
				return err
			}
		}

		// The rounding remainder is less than one base unit per validator. It
		// goes to the community pool, which is funded from the epixmint module
		// account like the community share above.
		if remainderAmount.IsPositive() {
			remainderCoins := sdk.NewCoins(sdk.NewCoin(params.MintDenom, remainderAmount))
			epixmintModuleAddr := k.accountKeeper.GetModuleAddress(types.ModuleName)
			if err := k.distributionKeeper.FundCommunityPool(ctx, remainderCoins, epixmintModuleAddr); err != nil {
				return err
			}
		}

		// Emit staking rewards event
		sdkCtx.EventManager().EmitEvent(
			sdk.NewEvent(
				types.EventTypeMint,
				sdk.NewAttribute("staking_rewards_amount", allocatedAmount.String()),
				sdk.NewAttribute("staking_rewards_remainder_to_community_pool", remainderAmount.String()),
			),
		)
	}

	return nil
}

// getBondedValidators returns the bonded validators and their total voting power.
//
// It reads the staking last-validator-power index, which holds only the
// validators that were in the bonded set at the end of the last block, and
// loads just those records. The index is bounded by the staking MaxValidators
// param, so the cost per block does not grow with the number of unbonded
// validator records. The index is ordered by operator address, the same order
// a scan over all validator records gives.
func (k Keeper) getBondedValidators(ctx context.Context) ([]stakingtypes.Validator, math.Int, error) {
	iterator, err := k.stakingKeeper.LastValidatorsIterator(ctx)
	if err != nil {
		return nil, math.ZeroInt(), err
	}
	defer iterator.Close()

	var bondedValidators []stakingtypes.Validator
	totalVotingPower := math.ZeroInt()

	for ; iterator.Valid(); iterator.Next() {
		operator := sdk.ValAddress(stakingtypes.AddressFromLastValidatorPowerKey(iterator.Key()))

		validator, err := k.stakingKeeper.GetValidator(ctx, operator)
		if err != nil {
			// An index entry without a validator record has nobody to pay.
			if errors.Is(err, stakingtypes.ErrNoValidatorFound) {
				continue
			}
			return nil, math.ZeroInt(), err
		}

		if validator.IsBonded() {
			bondedValidators = append(bondedValidators, validator)
			totalVotingPower = totalVotingPower.Add(validator.GetTokens())
		}
	}

	return bondedValidators, totalVotingPower, nil
}

// splitByVotingPower splits amount between the validators in proportion to
// their tokens, rounding each share down to a whole coin. It returns the
// share of each validator, in the same order, and the sum of the shares. The
// sum is at most amount and falls short of it by less than one base unit per
// validator. totalVotingPower must be the non-zero sum of the validators'
// tokens.
func splitByVotingPower(amount math.Int, validators []stakingtypes.Validator, totalVotingPower math.Int) ([]math.Int, math.Int) {
	shares := make([]math.Int, len(validators))
	sum := math.ZeroInt()

	for i, validator := range validators {
		// amount * tokens / total, on big.Int so the product cannot overflow
		// the 256 bit limit of math.Int. The result is at most amount.
		share := new(big.Int).Mul(amount.BigInt(), validator.GetTokens().BigInt())
		share.Quo(share, totalVotingPower.BigInt())

		shares[i] = math.NewIntFromBigInt(share)
		sum = sum.Add(shares[i])
	}

	return shares, sum
}

// allocateTokensToValidators credits each bonded validator with its amount of
// denom. The caller must ensure the sum of the amounts has already been
// transferred to the distribution module.
func (k Keeper) allocateTokensToValidators(ctx context.Context, bondedValidators []stakingtypes.Validator, amounts []math.Int, denom string) error {
	for i, validator := range bondedValidators {
		if !amounts[i].IsPositive() {
			continue
		}

		validatorTokens := sdk.NewDecCoinsFromCoins(sdk.NewCoin(denom, amounts[i]))

		// Allocate tokens to validator
		err := k.distributionKeeper.AllocateTokensToValidator(ctx, validator, validatorTokens)
		if err != nil {
			return err
		}
	}

	return nil
}
