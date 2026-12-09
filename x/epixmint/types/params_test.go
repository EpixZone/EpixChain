package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/epixmint/types"

	"cosmossdk.io/math"
)

func TestDefaultParams(t *testing.T) {
	params := types.DefaultParams()

	require.Equal(t, "aepix", params.MintDenom)
	require.Equal(t, uint64(6), params.BlockTimeSeconds)
	require.True(t, params.InitialAnnualMintAmount.IsPositive())
	require.True(t, params.MaxSupply.IsPositive())
	require.True(t, params.MaxSupply.GT(params.InitialAnnualMintAmount))
	require.Equal(t, math.LegacyMustNewDecFromStr("0.25"), params.AnnualReductionRate)
}

func TestParamsValidate(t *testing.T) {
	testCases := []struct {
		name     string
		params   types.Params
		expError bool
	}{
		{
			name:     "default params",
			params:   types.DefaultParams(),
			expError: false,
		},
		{
			name: "invalid mint denom",
			params: types.Params{
				MintDenom:               "",
				InitialAnnualMintAmount: math.NewInt(1000),
				AnnualReductionRate:     math.LegacyMustNewDecFromStr("0.25"),
				BlockTimeSeconds:        6,
				MaxSupply:               math.NewInt(10000),
				CommunityPoolRate:       math.LegacyMustNewDecFromStr("0.02"),
				StakingRewardsRate:      math.LegacyMustNewDecFromStr("0.98"),
			},
			expError: true,
		},
		{
			name: "negative initial annual mint amount",
			params: types.Params{
				MintDenom:               "aepix",
				InitialAnnualMintAmount: math.NewInt(-1000),
				AnnualReductionRate:     math.LegacyMustNewDecFromStr("0.25"),
				BlockTimeSeconds:        6,
				MaxSupply:               math.NewInt(10000),
				CommunityPoolRate:       math.LegacyMustNewDecFromStr("0.02"),
				StakingRewardsRate:      math.LegacyMustNewDecFromStr("0.98"),
			},
			expError: true,
		},
		{
			name: "negative max supply",
			params: types.Params{
				MintDenom:               "aepix",
				InitialAnnualMintAmount: math.NewInt(1000),
				AnnualReductionRate:     math.LegacyMustNewDecFromStr("0.25"),
				BlockTimeSeconds:        6,
				MaxSupply:               math.NewInt(-10000),
				CommunityPoolRate:       math.LegacyMustNewDecFromStr("0.02"),
				StakingRewardsRate:      math.LegacyMustNewDecFromStr("0.98"),
			},
			expError: true,
		},
		{
			name: "zero block time seconds",
			params: types.Params{
				MintDenom:               "aepix",
				InitialAnnualMintAmount: math.NewInt(1000),
				AnnualReductionRate:     math.LegacyMustNewDecFromStr("0.25"),
				BlockTimeSeconds:        0,
				MaxSupply:               math.NewInt(10000),
				CommunityPoolRate:       math.LegacyMustNewDecFromStr("0.02"),
				StakingRewardsRate:      math.LegacyMustNewDecFromStr("0.98"),
			},
			expError: true,
		},
		{
			name: "block time seconds exceeds one year",
			params: types.Params{
				MintDenom:               "aepix",
				InitialAnnualMintAmount: math.NewInt(1000),
				AnnualReductionRate:     math.LegacyMustNewDecFromStr("0.25"),
				BlockTimeSeconds:        types.SecondsPerYear + 1,
				MaxSupply:               math.NewInt(10000),
				CommunityPoolRate:       math.LegacyMustNewDecFromStr("0.02"),
				StakingRewardsRate:      math.LegacyMustNewDecFromStr("0.98"),
			},
			expError: true,
		},
		{
			name: "block time seconds equal to one year is the upper bound",
			params: types.Params{
				MintDenom:                  "aepix",
				InitialAnnualMintAmount:    math.NewInt(1000),
				AnnualReductionRate:        math.LegacyMustNewDecFromStr("0.25"),
				BlockTimeSeconds:           types.SecondsPerYear,
				MaxSupply:                  math.NewInt(10000),
				CommunityPoolRate:          math.LegacyMustNewDecFromStr("0.02"),
				StakingRewardsRate:         math.LegacyMustNewDecFromStr("0.98"),
				MinValidatorSelfDelegation: math.NewInt(1000000),
			},
			expError: false,
		},
		{
			name: "valid custom params",
			params: types.Params{
				MintDenom:                  "uepix",
				InitialAnnualMintAmount:    math.NewInt(1000000),
				AnnualReductionRate:        math.LegacyMustNewDecFromStr("0.25"),
				BlockTimeSeconds:           5, // 5 second blocks
				MaxSupply:                  math.NewInt(100000000),
				CommunityPoolRate:          math.LegacyMustNewDecFromStr("0.02"),
				StakingRewardsRate:         math.LegacyMustNewDecFromStr("0.98"),
				MinValidatorSelfDelegation: math.NewInt(1000000),
			},
			expError: false,
		},
		{
			name:     "zero initial annual mint amount",
			params:   withParams(func(p *types.Params) { p.InitialAnnualMintAmount = math.ZeroInt() }),
			expError: true,
		},
		{
			name:     "initial annual mint amount of 1 switches emission off",
			params:   withParams(func(p *types.Params) { p.InitialAnnualMintAmount = math.OneInt() }),
			expError: false,
		},
		{
			name:     "zero max supply",
			params:   withParams(func(p *types.Params) { p.MaxSupply = math.ZeroInt() }),
			expError: true,
		},
		{
			name:     "zero min validator self delegation",
			params:   withParams(func(p *types.Params) { p.MinValidatorSelfDelegation = math.ZeroInt() }),
			expError: true,
		},
		{
			name:     "min validator self delegation of 1",
			params:   withParams(func(p *types.Params) { p.MinValidatorSelfDelegation = math.OneInt() }),
			expError: false,
		},
		{
			name:     "negative min validator self delegation",
			params:   withParams(func(p *types.Params) { p.MinValidatorSelfDelegation = math.NewInt(-1) }),
			expError: true,
		},
		{
			name: "initial annual mint amount above max supply",
			params: withParams(func(p *types.Params) {
				p.InitialAnnualMintAmount = p.MaxSupply.AddRaw(1)
			}),
			expError: true,
		},
		{
			name: "initial annual mint amount with three extra zeros",
			params: withParams(func(p *types.Params) {
				p.InitialAnnualMintAmount = p.InitialAnnualMintAmount.MulRaw(1000)
			}),
			expError: true,
		},
		{
			name: "initial annual mint amount equal to max supply",
			params: withParams(func(p *types.Params) {
				p.InitialAnnualMintAmount = p.MaxSupply
			}),
			expError: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.params.Validate()
			if tc.expError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

// withParams returns the default params after applying change.
func withParams(change func(p *types.Params)) types.Params {
	p := types.DefaultParams()
	change(&p)
	return p
}

func TestParamsString(t *testing.T) {
	params := types.DefaultParams()
	str := params.String()

	require.Contains(t, str, "Mint Params:")
	require.Contains(t, str, "aepix")
	require.Contains(t, str, "10527000000000000000000000000") // Initial annual mint amount
	require.Contains(t, str, "0.250000000000000000")          // Annual reduction rate
	require.Contains(t, str, "6")                             // Block time seconds
}
