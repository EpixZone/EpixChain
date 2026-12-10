package keeper_test

import (
	"github.com/cosmos/evm/x/epixmint/types"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// newValidator puts a validator record with the given min_self_delegation in
// the mock staking keeper, the way the staking module has stored it by the
// time it calls AfterValidatorCreated, and returns its operator address.
func (s *KeeperTestSuite) newValidator(name string, minSelfDelegation math.Int) sdk.ValAddress {
	operator := sdk.ValAddress([]byte(name))
	s.stakingKeeper.validators = append(s.stakingKeeper.validators, stakingtypes.Validator{
		OperatorAddress:   operator.String(),
		Status:            stakingtypes.Unbonded,
		Tokens:            math.ZeroInt(),
		MinSelfDelegation: minSelfDelegation,
	})
	return operator
}

func (s *KeeperTestSuite) TestHooks_AfterValidatorCreated() {
	minimum := types.DefaultParams().MinValidatorSelfDelegation // 1M EPIX

	testCases := []struct {
		name              string
		height            int64
		storeParams       bool
		minSelfDelegation math.Int
		expErr            string
	}{
		{"below the minimum", 10, true, math.OneInt(), "must be at least the network minimum"},
		{"one below the minimum", 10, true, minimum.SubRaw(1), "must be at least the network minimum"},
		{"exactly the minimum", 10, true, minimum, ""},
		{"above the minimum", 10, true, minimum.MulRaw(5), ""},
		{"below the minimum at a large height", 5_000_000, true, math.OneInt(), "must be at least the network minimum"},
		{"genesis validator below the minimum, height 0", 0, true, math.OneInt(), ""},
		{"genesis validator before the params are stored, height 0", 0, false, math.OneInt(), ""},
		{"genesis validator before the params are stored, initial height above 1", 5_000_000, false, math.OneInt(), ""},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			s.SetupTest()
			if tc.storeParams {
				s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))
			}

			operator := s.newValidator("new-validator", tc.minSelfDelegation)
			err := s.keeper.Hooks().AfterValidatorCreated(s.ctx.WithBlockHeight(tc.height), operator)
			if tc.expErr == "" {
				s.Require().NoError(err)
				return
			}
			s.Require().ErrorContains(err, tc.expErr)
		})
	}
}

// The minimum follows the param: after governance lowers it, a smaller
// validator is accepted.
func (s *KeeperTestSuite) TestHooks_AfterValidatorCreatedFollowsParam() {
	s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))
	ctx := s.ctx.WithBlockHeight(10)

	operator := s.newValidator("small", math.NewInt(1000))
	s.Require().Error(s.keeper.Hooks().AfterValidatorCreated(ctx, operator))

	params := types.DefaultParams()
	params.MinValidatorSelfDelegation = math.NewInt(1000)
	s.Require().NoError(s.keeper.SetParams(ctx, params))
	s.Require().NoError(s.keeper.Hooks().AfterValidatorCreated(ctx, operator))

	// A validator the staking keeper does not know is an error, not a pass.
	s.Require().ErrorIs(
		s.keeper.Hooks().AfterValidatorCreated(ctx, sdk.ValAddress([]byte("missing"))),
		stakingtypes.ErrNoValidatorFound,
	)
}

// The other hooks never stand in the way of the staking module.
func (s *KeeperTestSuite) TestHooks_OthersDoNothing() {
	s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))
	ctx := s.ctx.WithBlockHeight(10)
	hooks := s.keeper.Hooks()

	val := sdk.ValAddress([]byte("val"))
	cons := sdk.ConsAddress([]byte("cons"))
	del := sdk.AccAddress([]byte("del"))

	s.Require().NoError(hooks.BeforeValidatorModified(ctx, val))
	s.Require().NoError(hooks.AfterValidatorRemoved(ctx, cons, val))
	s.Require().NoError(hooks.AfterValidatorBonded(ctx, cons, val))
	s.Require().NoError(hooks.AfterValidatorBeginUnbonding(ctx, cons, val))
	s.Require().NoError(hooks.BeforeDelegationCreated(ctx, del, val))
	s.Require().NoError(hooks.BeforeDelegationSharesModified(ctx, del, val))
	s.Require().NoError(hooks.BeforeDelegationRemoved(ctx, del, val))
	s.Require().NoError(hooks.AfterDelegationModified(ctx, del, val))
	s.Require().NoError(hooks.BeforeValidatorSlashed(ctx, val, math.LegacyOneDec()))
	s.Require().NoError(hooks.AfterUnbondingInitiated(ctx, 1))
}
