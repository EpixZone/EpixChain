package keeper_test

import (
	"math/rand"

	"github.com/cosmos/evm/x/epixmint"
	"github.com/cosmos/evm/x/epixmint/keeper"
	"github.com/cosmos/evm/x/epixmint/types"

	sdkmath "cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/codec"
)

// blocksPerYear6s is the number of blocks per year with 6 second blocks.
const blocksPerYear6s = int64(5_256_000)

// heightOnlyPosition is the emission schedule position the chain used before
// it had an anchor: height / blocks per year.
func heightOnlyPosition(height int64, blockTimeSeconds uint64) sdkmath.LegacyDec {
	blocksPerYear := sdkmath.LegacyNewDec(int64(types.SecondsPerYear / blockTimeSeconds)) //nolint:gosec // test values are small
	return sdkmath.LegacyNewDec(height).Quo(blocksPerYear)
}

// annualRateAt returns initial * (1 - reduction)^years, truncated, the way
// the keeper computes the annual rate from a schedule position.
func annualRateAt(params types.Params, years sdkmath.LegacyDec) sdkmath.Int {
	decay := keeper.ApproximateDecayWithDec(sdkmath.LegacyOneDec().Sub(params.AnnualReductionRate), years)
	return sdkmath.LegacyNewDecFromInt(params.InitialAnnualMintAmount).Mul(decay).TruncateInt()
}

// perBlockAt returns the per block mint for a schedule position, the way the
// keeper computes it.
func perBlockAt(params types.Params, years sdkmath.LegacyDec) sdkmath.Int {
	decay := keeper.ApproximateDecayWithDec(sdkmath.LegacyOneDec().Sub(params.AnnualReductionRate), years)
	blocksPerYear := sdkmath.LegacyNewDec(int64(types.SecondsPerYear / params.BlockTimeSeconds)) //nolint:gosec // test values are small
	return sdkmath.LegacyNewDecFromInt(params.InitialAnnualMintAmount).Mul(decay).Quo(blocksPerYear).TruncateInt()
}

// mintAt runs the minting of one block at the given height and returns the
// minted amount.
func (s *KeeperTestSuite) mintAt(height int64) sdkmath.Int {
	s.bankKeeper.MintCalled = false
	s.bankKeeper.LastMintedAmount = sdkmath.ZeroInt()
	s.Require().NoError(s.keeper.MintCoins(s.ctx.WithBlockHeight(height)))
	return s.bankKeeper.LastMintedAmount
}

// annualProvisionsAt returns the AnnualProvisions query result at a height.
func (s *KeeperTestSuite) annualProvisionsAt(height int64) sdkmath.Int {
	res, err := s.keeper.AnnualProvisions(s.ctx.WithBlockHeight(height), &types.QueryAnnualProvisionsRequest{})
	s.Require().NoError(err)
	return res.AnnualProvisions
}

// updateParamsAt runs a governance param update at a height.
func (s *KeeperTestSuite) updateParamsAt(height int64, params types.Params) {
	_, err := s.keeper.UpdateParams(s.ctx.WithBlockHeight(height), &types.MsgUpdateParams{
		Authority: s.keeper.GetAuthority(),
		Params:    params,
	})
	s.Require().NoError(err)
}

// setLowSupply keeps the supply cap out of the way.
func (s *KeeperTestSuite) setLowSupply() {
	s.bankKeeper.SetSupply(types.DefaultParams().MintDenom, sdkmath.NewIntWithDecimal(1, 24))
}

// A chain that has no anchor stored must mint exactly what the height only
// formula gives, block for block, and must not grow an anchor by itself.
func (s *KeeperTestSuite) TestEmission_NoAnchorMintsByHeight() {
	heights := []int64{
		0, 1, 2, 3, 1000, 123_457,
		blocksPerYear6s - 1, blocksPerYear6s, blocksPerYear6s + 1,
		7_884_000, 6 * blocksPerYear6s,
		20*blocksPerYear6s - 1, 20 * blocksPerYear6s, 20*blocksPerYear6s + 1,
		21*blocksPerYear6s - 1, 21 * blocksPerYear6s, 200_000_000,
	}
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 400; i++ {
		heights = append(heights, rng.Int63n(120_000_000))
	}

	// 7 and 31536 do not divide the year evenly or give few blocks per year.
	for _, blockTime := range []uint64{6, 2, 5, 7, 31_536} {
		s.SetupTest()
		params := types.DefaultParams()
		params.BlockTimeSeconds = blockTime
		s.Require().NoError(s.keeper.SetParams(s.ctx, params))
		s.setLowSupply()

		for _, height := range heights {
			years := heightOnlyPosition(height, blockTime)

			s.Require().Equal(years.String(), s.keeper.EmissionYearsElapsed(s.ctx, height).String(),
				"position at height %d with %ds blocks", height, blockTime)
			s.Require().Equal(perBlockAt(params, years).String(), s.mintAt(height).String(),
				"mint at height %d with %ds blocks", height, blockTime)
			s.Require().Equal(annualRateAt(params, years).String(), s.annualProvisionsAt(height).String(),
				"annual provisions at height %d with %ds blocks", height, blockTime)
		}

		_, found := s.keeper.GetEmissionAnchor(s.ctx)
		s.Require().False(found, "minting and queries must not store an anchor")
	}
}

// Changing a param other than block_time_seconds must not store an anchor.
func (s *KeeperTestSuite) TestEmission_OtherParamChangesStoreNoAnchor() {
	s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))
	s.setLowSupply()

	height := 3 * blocksPerYear6s / 2
	params := types.DefaultParams()
	params.CommunityPoolRate = sdkmath.LegacyMustNewDecFromStr("0.05")
	params.StakingRewardsRate = sdkmath.LegacyMustNewDecFromStr("0.95")
	params.MinValidatorSelfDelegation = sdkmath.NewInt(5)
	s.updateParamsAt(height, params)

	// The same params again, as the upgrade handlers do.
	s.Require().NoError(s.keeper.SetParams(s.ctx.WithBlockHeight(height+10), params))

	_, found := s.keeper.GetEmissionAnchor(s.ctx)
	s.Require().False(found)
	s.Require().Equal(perBlockAt(params, heightOnlyPosition(height+11, 6)).String(), s.mintAt(height+11).String())
}

// A block time change must leave the chain at the same point of the decay
// curve: the annual rate is the same right before and right after, and the
// per block mint is the annual rate split over the new number of blocks.
func (s *KeeperTestSuite) TestEmission_BlockTimeChangeKeepsPosition() {
	testCases := []struct {
		name         string
		height       int64
		newBlockTime uint64
	}{
		{"year 1, 6s to 2s", blocksPerYear6s, 2},
		{"year 1, 6s to 3s", blocksPerYear6s, 3},
		{"year 1, 6s to 12s", blocksPerYear6s, 12},
		{"year 1.5, 6s to 2s", 7_884_000, 2},
		{"year 6, 6s to 2s", 6 * blocksPerYear6s, 2},
		{"year 6, 6s to 5s", 6 * blocksPerYear6s, 5},
		{"odd height, 6s to 7s", 12_345_679, 7},
		{"unit typo 6000", blocksPerYear6s, 6000},
		{"early chain, 6s to 2s", 10, 2},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			s.SetupTest()
			oldParams := types.DefaultParams()
			s.Require().NoError(s.keeper.SetParams(s.ctx, oldParams))
			s.setLowSupply()

			position := heightOnlyPosition(tc.height, 6)
			annualBefore := s.annualProvisionsAt(tc.height)
			mintBefore := s.mintAt(tc.height)
			s.Require().Equal(annualRateAt(oldParams, position).String(), annualBefore.String())

			// Governance executes in the EndBlocker of this height.
			newParams := types.DefaultParams()
			newParams.BlockTimeSeconds = tc.newBlockTime
			s.updateParamsAt(tc.height, newParams)

			anchor, found := s.keeper.GetEmissionAnchor(s.ctx)
			s.Require().True(found)
			s.Require().Equal(tc.height, anchor.Height)
			s.Require().Equal(position.String(), anchor.YearsElapsed.String())

			// Same point of the curve at the height of the change.
			s.Require().Equal(annualBefore.String(), s.annualProvisionsAt(tc.height).String(),
				"annual rate moved when block time changed")
			s.Require().Equal(position.String(), s.keeper.EmissionYearsElapsed(s.ctx, tc.height).String())

			// The next block is one new-length block further along.
			newBlocksPerYear := int64(types.SecondsPerYear / tc.newBlockTime) //nolint:gosec // test values are small
			next := position.Add(sdkmath.LegacyNewDec(1).Quo(sdkmath.LegacyNewDec(newBlocksPerYear)))
			mintAfter := s.mintAt(tc.height + 1)
			s.Require().Equal(perBlockAt(newParams, next).String(), mintAfter.String())

			// The yearly amount is kept: per block mint times blocks per year
			// is the same before and after, up to the decay of one new-length
			// block (at most 1/newBlocksPerYear of the rate) and the
			// truncation of the per block amount.
			yearlyBefore := mintBefore.MulRaw(blocksPerYear6s)
			yearlyAfter := mintAfter.MulRaw(newBlocksPerYear)
			diff := yearlyBefore.Sub(yearlyAfter).Abs()
			s.Require().True(diff.LT(yearlyBefore.QuoRaw(newBlocksPerYear)),
				"yearly mint went from %s to %s", yearlyBefore, yearlyAfter)

			// One year of new-length blocks later the chain is exactly one
			// schedule year further, the same as a chain that kept 6s blocks.
			s.Require().Equal(
				annualRateAt(oldParams, heightOnlyPosition(tc.height+blocksPerYear6s, 6)).String(),
				s.annualProvisionsAt(tc.height+newBlocksPerYear).String(),
			)
		})
	}
}

// The numbers a 6s to 2s change gave before the anchor existed, to show what
// the anchor prevents: at year 6 the annual rate went from about 1.87B EPIX
// back up to about 5.92B EPIX.
func (s *KeeperTestSuite) TestEmission_BlockTimeChangeAtYearSix() {
	s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))
	s.setLowSupply()

	height := 6 * blocksPerYear6s
	before := s.annualProvisionsAt(height)
	s.Require().Equal("1873579833984375000000000000", before.String())

	params := types.DefaultParams()
	params.BlockTimeSeconds = 2
	s.updateParamsAt(height, params)

	s.Require().Equal(before.String(), s.annualProvisionsAt(height).String())

	// Without the anchor the position would be height / 15,768,000 = 2 years.
	withoutAnchor := annualRateAt(params, heightOnlyPosition(height, 2))
	s.Require().Equal("5921437500000000000000000000", withoutAnchor.String())
	s.Require().True(s.annualProvisionsAt(height + 1).LT(before))
}

// Two block time changes in a row: the position is the sum of the three
// stretches, each counted with the blocks per year it was made under.
func (s *KeeperTestSuite) TestEmission_TwoBlockTimeChanges() {
	s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))
	s.setLowSupply()

	firstChange := int64(4_000_001)
	secondChange := firstChange + 9_000_000
	end := secondChange + 1_234_567

	twoSeconds := types.DefaultParams()
	twoSeconds.BlockTimeSeconds = 2
	twelveSeconds := types.DefaultParams()
	twelveSeconds.BlockTimeSeconds = 12

	dec := sdkmath.LegacyNewDec
	afterFirst := dec(firstChange).Quo(dec(blocksPerYear6s))
	afterSecond := afterFirst.Add(dec(secondChange - firstChange).Quo(dec(15_768_000)))
	atEnd := afterSecond.Add(dec(end - secondChange).Quo(dec(2_628_000)))

	annual := s.annualProvisionsAt(firstChange)
	s.updateParamsAt(firstChange, twoSeconds)
	s.Require().Equal(annual.String(), s.annualProvisionsAt(firstChange).String())
	s.Require().Equal(perBlockAt(twoSeconds, afterFirst.Add(dec(1000).Quo(dec(15_768_000)))).String(),
		s.mintAt(firstChange+1000).String())

	annual = s.annualProvisionsAt(secondChange)
	s.Require().Equal(annualRateAt(twoSeconds, afterSecond).String(), annual.String())
	s.updateParamsAt(secondChange, twelveSeconds)
	s.Require().Equal(annual.String(), s.annualProvisionsAt(secondChange).String())

	anchor, found := s.keeper.GetEmissionAnchor(s.ctx)
	s.Require().True(found)
	s.Require().Equal(secondChange, anchor.Height)
	s.Require().Equal(afterSecond.String(), anchor.YearsElapsed.String())

	s.Require().Equal(atEnd.String(), s.keeper.EmissionYearsElapsed(s.ctx, end).String())
	s.Require().Equal(perBlockAt(twelveSeconds, atEnd).String(), s.mintAt(end).String())
	s.Require().Equal(annualRateAt(twelveSeconds, atEnd).String(), s.annualProvisionsAt(end).String())

	// Two changes that pass in the same block: the second one starts from
	// the anchor of the first and the position still does not move.
	s.updateParamsAt(end, twoSeconds)
	s.updateParamsAt(end, types.DefaultParams())
	s.Require().Equal(atEnd.String(), s.keeper.EmissionYearsElapsed(s.ctx, end).String())
	s.Require().Equal(perBlockAt(types.DefaultParams(), atEnd.Add(dec(1).Quo(dec(blocksPerYear6s)))).String(),
		s.mintAt(end+1).String())
}

// The annual rate never goes up over a block time change, for a walk of
// changes at arbitrary heights.
func (s *KeeperTestSuite) TestEmission_RateNeverRisesAcrossChanges() {
	s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))
	s.setLowSupply()

	rng := rand.New(rand.NewSource(11))
	blockTimes := []uint64{1, 2, 3, 5, 6, 7, 12, 30, 60}

	height := int64(1)
	previous := s.annualProvisionsAt(height)
	for i := 0; i < 200; i++ {
		height += 1 + rng.Int63n(3_000_000)
		beforeChange := s.annualProvisionsAt(height)
		s.Require().True(beforeChange.LTE(previous), "rate rose between changes at height %d", height)

		params := types.DefaultParams()
		params.BlockTimeSeconds = blockTimes[rng.Intn(len(blockTimes))]
		s.updateParamsAt(height, params)

		afterChange := s.annualProvisionsAt(height)
		s.Require().Equal(beforeChange.String(), afterChange.String(), "rate moved at change %d (height %d)", i, height)
		previous = afterChange
	}
}

// An anchor that is ahead of the chain holds the position instead of letting
// it go below the anchor.
func (s *KeeperTestSuite) TestEmission_AnchorAheadOfChain() {
	s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))
	s.setLowSupply()

	years := sdkmath.LegacyMustNewDecFromStr("2.5")
	s.keeper.SetEmissionAnchor(s.ctx, types.EmissionAnchor{Height: 1_000_000, YearsElapsed: years})

	s.Require().Equal(years.String(), s.keeper.EmissionYearsElapsed(s.ctx, 10).String())
	s.Require().Equal(perBlockAt(types.DefaultParams(), years).String(), s.mintAt(10).String())
	s.Require().Equal(years.String(), s.keeper.EmissionYearsElapsed(s.ctx, 1_000_000).String())
	s.Require().True(s.keeper.EmissionYearsElapsed(s.ctx, 1_000_001).GT(years))
}

// A stored position of more years than fit an int64 mints the tail rate and
// answers the emission queries. Genesis validation refuses such a value, so
// the anchor is stored directly here.
func (s *KeeperTestSuite) TestEmission_AnchorFarPastTheSchedule() {
	params := types.DefaultParams()
	s.Require().NoError(s.keeper.SetParams(s.ctx, params))
	s.setLowSupply()

	years := sdkmath.LegacyMustNewDecFromStr("10000000000000000000")
	s.keeper.SetEmissionAnchor(s.ctx, types.EmissionAnchor{Height: 1, YearsElapsed: years})
	tail := sdkmath.LegacyNewDec(keeper.MaxDecayYears)

	s.Require().NoError(s.keeper.BeginBlocker(s.ctx.WithBlockHeight(1)))
	s.Require().True(s.bankKeeper.MintCalled, "the block must mint")
	s.Require().Equal(perBlockAt(params, tail).String(), s.bankKeeper.LastMintedAmount.String())
	s.Require().Equal(perBlockAt(params, tail).String(), s.mintAt(2).String())
	s.Require().Equal(annualRateAt(params, tail).String(), s.annualProvisionsAt(1).String())
	_, err := s.keeper.Inflation(s.ctx.WithBlockHeight(1), &types.QueryInflationRequest{})
	s.Require().NoError(err)
}

// exportAt exports the module genesis the way the app does: with a context
// at the last committed height.
func (s *KeeperTestSuite) exportAt(lastHeight int64) *types.GenesisState {
	return epixmint.ExportGenesis(s.ctx.WithBlockHeight(lastHeight), s.keeper)
}

// importAt starts a fresh keeper from a genesis. initChainHeight is the
// height of the InitChain context: 0 for a chain with initial height 1, the
// initial height itself otherwise.
func (s *KeeperTestSuite) importAt(genState *types.GenesisState, initChainHeight int64) {
	s.SetupTest()
	s.setLowSupply()
	epixmint.InitGenesis(s.ctx.WithBlockHeight(initChainHeight), s.keeper, genState)
}

// A chain started from an exported genesis must go on from the same point of
// the decay curve, both when it keeps its heights and when it restarts at
// height 1.
func (s *KeeperTestSuite) TestGenesis_ExportImportKeepsPosition() {
	lastHeight := 2 * blocksPerYear6s // two years in

	setups := []struct {
		name  string
		setup func()
	}{
		{"chain without an anchor", func() {}},
		{"chain that changed block time", func() {
			params := types.DefaultParams()
			params.BlockTimeSeconds = 2
			s.updateParamsAt(blocksPerYear6s, params)
		}},
	}

	restarts := []struct {
		name            string
		initChainHeight int64
		firstBlock      int64
	}{
		{"same heights", lastHeight + 1, lastHeight + 1},
		{"zero height export", 0, 1},
		{"initial height set by hand", 777, 777},
	}

	for _, setup := range setups {
		for _, restart := range restarts {
			s.Run(setup.name+", "+restart.name, func() {
				s.SetupTest()
				s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))
				s.setLowSupply()
				setup.setup()

				// What the old chain would do in its next blocks.
				params := s.keeper.GetParams(s.ctx)
				const blocks = 50
				wantPosition := make([]sdkmath.LegacyDec, blocks)
				wantMint := make([]sdkmath.Int, blocks)
				for i := int64(0); i < blocks; i++ {
					wantPosition[i] = s.keeper.EmissionYearsElapsed(s.ctx, lastHeight+1+i)
					wantMint[i] = s.mintAt(lastHeight + 1 + i)
				}
				wantAnnual := s.annualProvisionsAt(lastHeight + 1)

				exported := s.exportAt(lastHeight)
				s.Require().Equal(wantPosition[0].String(), exported.EmissionYearsElapsed)
				s.Require().NoError(exported.Validate())

				// Through JSON, like a genesis file.
				jsonCodec := s.cdc.(codec.JSONCodec)
				bz := jsonCodec.MustMarshalJSON(exported)
				var genState types.GenesisState
				jsonCodec.MustUnmarshalJSON(bz, &genState)

				s.importAt(&genState, restart.initChainHeight)
				s.Require().Equal(params, s.keeper.GetParams(s.ctx))

				anchor, found := s.keeper.GetEmissionAnchor(s.ctx)
				s.Require().True(found)
				s.Require().Equal(restart.firstBlock, anchor.Height)
				s.Require().Equal(wantPosition[0].String(), anchor.YearsElapsed.String())

				// The first block is at exactly the same point.
				s.Require().Equal(wantAnnual.String(), s.annualProvisionsAt(restart.firstBlock).String())
				s.Require().Equal(wantMint[0].String(), s.mintAt(restart.firstBlock).String())

				// Later blocks follow the same curve. The position is a sum of
				// two rounded divisions now, so it may differ in the last of
				// its 18 decimals, which moves the per block mint by far less
				// than one part in 10^15.
				unit := sdkmath.LegacyNewDecWithPrec(1, 18)
				for i := int64(0); i < blocks; i++ {
					gotPosition := s.keeper.EmissionYearsElapsed(s.ctx, restart.firstBlock+i)
					s.Require().True(gotPosition.Sub(wantPosition[i]).Abs().LTE(unit),
						"block %d: position %s, want %s", i, gotPosition, wantPosition[i])

					gotMint := s.mintAt(restart.firstBlock + i)
					s.Require().True(gotMint.Sub(wantMint[i]).Abs().LT(wantMint[i].QuoRaw(1_000_000_000_000_000)),
						"block %d: mint %s, want %s", i, gotMint, wantMint[i])
				}

				// Exporting the restarted chain right away gives the same position again.
				s.Require().Equal(exported.EmissionYearsElapsed, s.exportAt(restart.firstBlock-1).EmissionYearsElapsed)
			})
		}
	}
}

// Without the position in the genesis a restart at height 1 goes back to the
// start of the curve. This is what the field is for.
func (s *KeeperTestSuite) TestGenesis_WithoutPositionCountsFromHeight() {
	s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))
	lastHeight := 2 * blocksPerYear6s
	exported := s.exportAt(lastHeight)

	// A genesis file written before the field existed.
	exported.EmissionYearsElapsed = ""
	s.Require().NoError(exported.Validate())
	s.importAt(exported, 0)

	_, found := s.keeper.GetEmissionAnchor(s.ctx)
	s.Require().False(found, "a genesis without the field must not store an anchor")
	s.Require().Equal(perBlockAt(types.DefaultParams(), heightOnlyPosition(1, 6)).String(), s.mintAt(1).String())

	// The same genesis started at a later initial height is read by height,
	// as before.
	s.importAt(exported, lastHeight+1)
	_, found = s.keeper.GetEmissionAnchor(s.ctx)
	s.Require().False(found)
	s.Require().Equal(perBlockAt(types.DefaultParams(), heightOnlyPosition(lastHeight+1, 6)).String(), s.mintAt(lastHeight+1).String())
}

// The default genesis and a genesis JSON without the field leave the store
// without an anchor, and an explicit "0" starts the curve at the first block
// even when the initial height is large.
func (s *KeeperTestSuite) TestGenesis_PositionField() {
	jsonCodec := s.cdc.(codec.JSONCodec)

	s.Require().Empty(types.DefaultGenesisState().EmissionYearsElapsed)

	var old types.GenesisState
	jsonCodec.MustUnmarshalJSON([]byte(`{"params":{"mint_denom":"aepix","initial_annual_mint_amount":"10527000000000000000000000000","annual_reduction_rate":"0.25","block_time_seconds":"6","max_supply":"42000000000000000000000000000","community_pool_rate":"0.020000000000000000","staking_rewards_rate":"0.980000000000000000","min_validator_self_delegation":"1000000000000000000000000"}}`), &old)
	s.Require().NoError(old.Validate())
	s.importAt(&old, 0)
	_, found := s.keeper.GetEmissionAnchor(s.ctx)
	s.Require().False(found)

	zero := types.DefaultGenesisState()
	zero.EmissionYearsElapsed = "0"
	s.Require().NoError(zero.Validate())
	s.importAt(zero, 5_000_000)
	anchor, found := s.keeper.GetEmissionAnchor(s.ctx)
	s.Require().True(found)
	s.Require().Equal(int64(5_000_000), anchor.Height)
	s.Require().True(anchor.YearsElapsed.IsZero())
	s.Require().Equal(types.DefaultParams().InitialAnnualMintAmount.String(), s.annualProvisionsAt(5_000_000).String())

	for _, bad := range []string{"-1", "-0.000000000000000001", "abc", "1.2.3", " ", "1000.5", "10000000000000000000"} {
		gs := types.DefaultGenesisState()
		gs.EmissionYearsElapsed = bad
		s.Require().Error(gs.Validate(), "emission_years_elapsed %q", bad)
		s.Require().Panics(func() { s.importAt(gs, 0) }, "emission_years_elapsed %q", bad)
	}
}
