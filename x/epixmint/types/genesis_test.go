package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/epixmint/types"

	"cosmossdk.io/math"
)

func TestDefaultGenesisState(t *testing.T) {
	genState := types.DefaultGenesisState()

	require.NotNil(t, genState)
	require.Equal(t, types.DefaultParams(), genState.Params)
}

func TestNewGenesisState(t *testing.T) {
	params := types.DefaultParams()
	genState := types.NewGenesisState(params)

	require.NotNil(t, genState)
	require.Equal(t, params, genState.Params)
}

func TestGenesisStateValidate(t *testing.T) {
	testCases := []struct {
		name     string
		genState *types.GenesisState
		expError bool
	}{
		{
			name:     "default genesis state",
			genState: types.DefaultGenesisState(),
			expError: false,
		},
		{
			name: "valid custom genesis state",
			genState: types.NewGenesisState(types.Params{
				MintDenom:                  "uepix",
				InitialAnnualMintAmount:    math.NewInt(1000000),
				AnnualReductionRate:        math.LegacyMustNewDecFromStr("0.25"),
				BlockTimeSeconds:           6,
				MaxSupply:                  math.NewInt(100000000),
				CommunityPoolRate:          math.LegacyMustNewDecFromStr("0.02"),
				StakingRewardsRate:         math.LegacyMustNewDecFromStr("0.98"),
				MinValidatorSelfDelegation: math.NewInt(1000000),
			}),
			expError: false,
		},
		{
			name: "invalid params in genesis state",
			genState: types.NewGenesisState(types.Params{
				MintDenom:               "", // Invalid empty denom
				InitialAnnualMintAmount: math.NewInt(1000000),
				AnnualReductionRate:     math.LegacyMustNewDecFromStr("0.25"),
				BlockTimeSeconds:        6,
				MaxSupply:               math.NewInt(100000000),
				CommunityPoolRate:       math.LegacyMustNewDecFromStr("0.02"),
				StakingRewardsRate:      math.LegacyMustNewDecFromStr("0.98"),
			}),
			expError: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.genState.Validate()
			if tc.expError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestGenesisState_EmissionYearsElapsed(t *testing.T) {
	testCases := []struct {
		name     string
		value    string
		expSet   bool
		expError bool
	}{
		{name: "empty means not set", value: "", expSet: false},
		{name: "zero is a position", value: "0", expSet: true},
		{name: "whole years", value: "2", expSet: true},
		{name: "18 decimals", value: "2.000000190258751903", expSet: true},
		{name: "negative", value: "-0.5", expError: true},
		{name: "not a number", value: "two", expError: true},
		{name: "more than 18 decimals", value: "1.0000000000000000001", expError: true},
		{name: "the largest allowed", value: "1000", expSet: true},
		{name: "just above the largest allowed", value: "1000.000000000000000001", expError: true},
		{name: "more years than fit an int64", value: "10000000000000000000", expError: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			gs := types.DefaultGenesisState()
			gs.EmissionYearsElapsed = tc.value

			years, set, err := gs.GetEmissionPosition()
			if tc.expError {
				require.Error(t, err)
				require.Error(t, gs.Validate())
				return
			}
			require.NoError(t, err)
			require.NoError(t, gs.Validate())
			require.Equal(t, tc.expSet, set)
			if set {
				require.Equal(t, math.LegacyMustNewDecFromStr(tc.value), years)
			}
		})
	}
}
