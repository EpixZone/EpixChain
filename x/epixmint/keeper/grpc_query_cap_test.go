package keeper_test

import (
	"github.com/cosmos/evm/x/epixmint/types"

	"cosmossdk.io/math"
)

// queryEmission returns the AnnualProvisions and Inflation query results at a height.
func (s *KeeperTestSuite) queryEmission(height int64) (math.Int, math.LegacyDec) {
	ctx := s.ctx.WithBlockHeight(height)
	provisions, err := s.keeper.AnnualProvisions(ctx, &types.QueryAnnualProvisionsRequest{})
	s.Require().NoError(err)
	inflation, err := s.keeper.Inflation(ctx, &types.QueryInflationRequest{})
	s.Require().NoError(err)
	return provisions.AnnualProvisions, inflation.Inflation
}

// Once the supply is at max supply nothing is minted, so the queries must
// report zero, at any age of the chain.
func (s *KeeperTestSuite) TestQueries_ZeroAtMaxSupply() {
	params := types.DefaultParams()
	s.Require().NoError(s.keeper.SetParams(s.ctx, params))

	for _, supply := range []math.Int{params.MaxSupply, params.MaxSupply.AddRaw(1)} {
		s.bankKeeper.SetSupply(params.MintDenom, supply)

		for _, height := range []int64{0, blocksPerYear6s, 25 * blocksPerYear6s} {
			s.bankKeeper.MintCalled = false
			s.Require().NoError(s.keeper.BeginBlocker(s.ctx.WithBlockHeight(height)))
			s.Require().False(s.bankKeeper.MintCalled, "nothing may be minted at the cap")

			provisions, inflation := s.queryEmission(height)
			s.Require().True(provisions.IsZero(), "annual provisions %s at height %d while nothing is minted", provisions, height)
			s.Require().True(inflation.IsZero(), "inflation %s at height %d while nothing is minted", inflation, height)
		}
	}
}

// Close to the cap the chain cannot mint more than the room that is left, so
// the queries must not report more than that.
func (s *KeeperTestSuite) TestQueries_LimitedToRoomUnderMaxSupply() {
	params := types.DefaultParams()
	s.Require().NoError(s.keeper.SetParams(s.ctx, params))

	room := math.NewIntWithDecimal(1000, 18) // 1000 EPIX left
	supply := params.MaxSupply.Sub(room)
	s.bankKeeper.SetSupply(params.MintDenom, supply)

	provisions, inflation := s.queryEmission(0)
	s.Require().Equal(room.String(), provisions.String())
	s.Require().Equal(math.LegacyNewDecFromInt(room).Quo(math.LegacyNewDecFromInt(supply)).String(), inflation.String())

	// The block itself mints the same limited amount.
	s.Require().NoError(s.keeper.BeginBlocker(s.ctx))
	s.Require().Equal(room.String(), s.bankKeeper.LastMintedAmount.String())
}

// Far from the cap the queries report the schedule rate, as before.
func (s *KeeperTestSuite) TestQueries_ScheduleRateBelowMaxSupply() {
	params := types.DefaultParams()
	s.Require().NoError(s.keeper.SetParams(s.ctx, params))

	supply := math.NewIntWithDecimal(1, 27) // 1B EPIX
	s.bankKeeper.SetSupply(params.MintDenom, supply)

	for _, height := range []int64{0, 1, blocksPerYear6s, 25 * blocksPerYear6s} {
		want := annualRateAt(params, heightOnlyPosition(height, 6))

		provisions, inflation := s.queryEmission(height)
		s.Require().Equal(want.String(), provisions.String())
		s.Require().Equal(math.LegacyNewDecFromInt(want).Quo(math.LegacyNewDecFromInt(supply)).String(), inflation.String())
	}

	// The inflation is a fraction, not a percentage: about 10.5 at 1B supply
	// and about 0.25 at 42B.
	_, inflation := s.queryEmission(0)
	s.Require().Equal("10.527000000000000000", inflation.String())

	// With no supply at all the inflation is reported as zero.
	s.bankKeeper.SetSupply(params.MintDenom, math.ZeroInt())
	provisions, inflation := s.queryEmission(0)
	s.Require().Equal(params.InitialAnnualMintAmount.String(), provisions.String())
	s.Require().True(inflation.IsZero())
}
