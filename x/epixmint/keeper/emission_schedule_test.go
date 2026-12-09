package keeper_test

import (
	"github.com/cosmos/evm/x/epixmint/types"

	sdkmath "cosmossdk.io/math"
)

// The figures the documentation gives for the schedule, checked against what
// the keeper mints block by block. The test uses 1000 blocks per year so it
// can walk through 22 years. The yearly figures barely depend on the number
// of blocks per year.
func (s *KeeperTestSuite) TestEmission_DocumentedSchedule() {
	const blocksPerYear = 1000

	params := types.DefaultParams()
	params.BlockTimeSeconds = types.SecondsPerYear / blocksPerYear
	s.Require().NoError(s.keeper.SetParams(s.ctx, params))
	s.setLowSupply()

	epix := sdkmath.NewIntWithDecimal(1, 18)
	million := sdkmath.NewInt(1_000_000)

	mintedInYear := make([]sdkmath.Int, 23) // index 1..22
	total := sdkmath.ZeroInt()
	for year := 1; year <= 22; year++ {
		mintedInYear[year] = sdkmath.ZeroInt()
		for block := 1; block <= blocksPerYear; block++ {
			height := int64((year-1)*blocksPerYear + block)
			mintedInYear[year] = mintedInYear[year].Add(s.mintAt(height))
		}
		if year <= 20 {
			total = total.Add(mintedInYear[year])
		}
	}

	inMillionEpix := func(amount sdkmath.Int) int64 {
		return amount.Quo(epix).Quo(million).Int64()
	}

	// Year 1 mints about 9.21B EPIX, not the 10.527B the rate starts at.
	s.Require().Equal(int64(9209), inMillionEpix(mintedInYear[1]))
	s.Require().True(mintedInYear[1].LT(params.InitialAnnualMintAmount))

	// Every year of the decay period mints 75% of the year before.
	for year := 2; year <= 20; year++ {
		want := mintedInYear[year-1].MulRaw(3).QuoRaw(4)
		diff := mintedInYear[year].Sub(want).Abs()
		s.Require().True(diff.LT(epix), "year %d minted %s, want about %s", year, mintedInYear[year], want)
	}
	s.Require().Equal(int64(2914), inMillionEpix(mintedInYear[5]))
	s.Require().Equal(int64(691), inMillionEpix(mintedInYear[10]))
	s.Require().Equal(int64(38), inMillionEpix(mintedInYear[20]))

	// About 36.7B EPIX is minted in 20 years, well short of the 42B cap.
	s.Require().Equal(int64(36722), inMillionEpix(total))
	s.Require().True(total.LT(params.MaxSupply.MulRaw(9).QuoRaw(10)))

	// From year 21 on every year mints the same tail amount, about 33.4M EPIX.
	s.Require().Equal(int64(33), inMillionEpix(mintedInYear[21]))
	s.Require().Equal(mintedInYear[21].String(), mintedInYear[22].String())
	s.Require().Equal(s.mintAt(20*blocksPerYear).String(), s.mintAt(20*blocksPerYear+500).String())
	s.Require().Equal(s.mintAt(20*blocksPerYear).String(), s.mintAt(30*blocksPerYear).String())
}
