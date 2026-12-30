package keeper

import (
	"context"

	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// Hooks implements the staking hooks of the epixmint module.
//
// The only hook that does anything is AfterValidatorCreated, which enforces
// the min_validator_self_delegation param. The staking module calls it for
// every new validator, whichever way the MsgCreateValidator arrived: as a
// plain transaction, inside an authz MsgExec or through the EVM staking
// precompile. The ante handler runs the same check earlier, but it only sees
// the top level messages of a Cosmos transaction.
type Hooks struct {
	k Keeper
}

var _ stakingtypes.StakingHooks = Hooks{}

// Hooks returns the staking hooks of the epixmint module.
func (k Keeper) Hooks() Hooks {
	return Hooks{k}
}

// AfterValidatorCreated refuses a new validator whose min_self_delegation is
// below the network minimum. The staking module requires the self-delegation
// of a new validator to be at least its min_self_delegation, so this one
// check also covers the amount that is self-delegated.
//
// Validators that already exist are not affected: the hook only runs when a
// validator is created. Genesis is not affected either:
//   - the hook does nothing at height 0, where genesis validators and gentxs
//     are processed (gentxs still go through the ante handler),
//   - it does nothing while the epixmint params are not in the store, which
//     is the case when the staking module loads its genesis validators,
//     because staking is initialised before epixmint,
//   - the staking module does not call it at all for an exported genesis.
func (h Hooks) AfterValidatorCreated(ctx context.Context, valAddr sdk.ValAddress) error {
	if sdk.UnwrapSDKContext(ctx).BlockHeight() == 0 {
		return nil
	}

	minSelfDelegation := h.k.GetMinValidatorSelfDelegation(ctx)
	if minSelfDelegation.IsNil() || !minSelfDelegation.IsPositive() {
		return nil
	}

	validator, err := h.k.stakingKeeper.GetValidator(ctx, valAddr)
	if err != nil {
		return err
	}

	if validator.MinSelfDelegation.LT(minSelfDelegation) {
		return errorsmod.Wrapf(
			sdkerrors.ErrInvalidRequest,
			"validator min_self_delegation of %s must be at least the network minimum of %s",
			validator.MinSelfDelegation.String(),
			minSelfDelegation.String(),
		)
	}

	return nil
}

// BeforeValidatorModified does nothing.
func (Hooks) BeforeValidatorModified(context.Context, sdk.ValAddress) error { return nil }

// AfterValidatorRemoved does nothing.
func (Hooks) AfterValidatorRemoved(context.Context, sdk.ConsAddress, sdk.ValAddress) error {
	return nil
}

// AfterValidatorConsKeyUpdated does nothing. A consensus key rotation keeps
// the validator and its min_self_delegation, so there is nothing to check.
func (Hooks) AfterValidatorConsKeyUpdated(context.Context, sdk.ConsAddress, sdk.ConsAddress, sdk.ValAddress) error {
	return nil
}

// AfterValidatorBonded does nothing.
func (Hooks) AfterValidatorBonded(context.Context, sdk.ConsAddress, sdk.ValAddress) error {
	return nil
}

// AfterValidatorBeginUnbonding does nothing.
func (Hooks) AfterValidatorBeginUnbonding(context.Context, sdk.ConsAddress, sdk.ValAddress) error {
	return nil
}

// BeforeDelegationCreated does nothing.
func (Hooks) BeforeDelegationCreated(context.Context, sdk.AccAddress, sdk.ValAddress) error {
	return nil
}

// BeforeDelegationSharesModified does nothing.
func (Hooks) BeforeDelegationSharesModified(context.Context, sdk.AccAddress, sdk.ValAddress) error {
	return nil
}

// BeforeDelegationRemoved does nothing.
func (Hooks) BeforeDelegationRemoved(context.Context, sdk.AccAddress, sdk.ValAddress) error {
	return nil
}

// AfterDelegationModified does nothing.
func (Hooks) AfterDelegationModified(context.Context, sdk.AccAddress, sdk.ValAddress) error {
	return nil
}

// BeforeValidatorSlashed does nothing.
func (Hooks) BeforeValidatorSlashed(context.Context, sdk.ValAddress, math.LegacyDec) error {
	return nil
}

// AfterUnbondingInitiated does nothing.
func (Hooks) AfterUnbondingInitiated(context.Context, uint64) error { return nil }
