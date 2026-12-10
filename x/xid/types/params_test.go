package types_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/xid/types"
)

// ValidateName refuses a name of more than 64 characters whatever the params
// say. A max_name_length above that had no effect, and a min_name_length
// above it, which a governance typo could set, refused every registration.
// The params must stay within the limit.
func TestParamsValidate_NameLengthsWithinTheNameLimit(t *testing.T) {
	require.NoError(t, types.DefaultParams().Validate())
	require.EqualValues(t, types.MaxNameLabelLength, types.DefaultParams().MaxNameLength)

	// The limit of the params is the limit ValidateName enforces.
	require.NoError(t, types.ValidateName(strings.Repeat("a", types.MaxNameLabelLength)))
	require.ErrorIs(t, types.ValidateName(strings.Repeat("a", types.MaxNameLabelLength+1)), types.ErrInvalidName)

	testCases := []struct {
		name     string
		min, max uint32
		expError string
	}{
		{name: "default", min: 1, max: 64},
		{name: "narrower", min: 3, max: 32},
		{name: "one length only, at the limit", min: 64, max: 64},
		{name: "max above the limit", min: 1, max: 65, expError: "max name length (65) must not exceed 64"},
		{name: "max far above the limit", min: 1, max: 640, expError: "max name length (640) must not exceed 64"},
		{name: "min above the limit", min: 100, max: 100, expError: "max name length (100) must not exceed 64"},
		{name: "min above max", min: 65, max: 64, expError: "min name length (65) must not exceed max name length (64)"},
		{name: "zero min", min: 0, max: 64, expError: "min name length must be greater than 0"},
		{name: "zero max", min: 1, max: 0, expError: "max name length must be greater than 0"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			params := types.Params{FeeDenom: types.DefaultFeeDenom, MinNameLength: tc.min, MaxNameLength: tc.max}
			err := params.Validate()
			if tc.expError == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.expError)
		})
	}
}
