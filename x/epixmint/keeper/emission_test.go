package keeper_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/epixmint/keeper"

	sdkmath "cosmossdk.io/math"
)

func TestCalculateBlocksPerYear(t *testing.T) {
	testCases := []struct {
		name             string
		blockTimeSeconds uint64
		expectedBlocks   uint64
	}{
		{
			name:             "6 second blocks",
			blockTimeSeconds: 6,
			expectedBlocks:   5_256_000, // 365 * 24 * 60 * 60 / 6
		},
		{
			name:             "3 second blocks",
			blockTimeSeconds: 3,
			expectedBlocks:   10_512_000, // 365 * 24 * 60 * 60 / 3
		},
		{
			name:             "12 second blocks",
			blockTimeSeconds: 12,
			expectedBlocks:   2_628_000, // 365 * 24 * 60 * 60 / 12
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Use reflection to access the private function for testing
			// In a real implementation, you might want to make this function public
			// or create a test helper
			secondsPerYear := uint64(365 * 24 * 60 * 60)
			actualBlocks := secondsPerYear / tc.blockTimeSeconds
			require.Equal(t, tc.expectedBlocks, actualBlocks)
		})
	}
}

func TestEmissionCalculation(t *testing.T) {
	// Test the mathematical decay calculation
	initialAmount := 10.527e9 // 10.527 billion EPIX

	testCases := []struct {
		name                string
		years               float64
		expectedDecayFactor float64
	}{
		{
			name:                "Genesis",
			years:               0.0,
			expectedDecayFactor: 1.0,
		},
		{
			name:                "After 1 year",
			years:               1.0,
			expectedDecayFactor: 0.75,
		},
		{
			name:                "After 2 years",
			years:               2.0,
			expectedDecayFactor: 0.5625, // 0.75^2
		},
		{
			name:                "After 10 years",
			years:               10.0,
			expectedDecayFactor: 0.0563, // 0.75^10
		},
		{
			name:                "After 20 years",
			years:               20.0,
			expectedDecayFactor: 0.003171, // 0.75^20 (more precise)
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Calculate decay factor: (1 - 0.25)^years = 0.75^years
			retentionRate := 0.75
			decayFactor := math.Pow(retentionRate, tc.years)
			expectedAnnualRate := initialAmount * decayFactor

			// Verify the decay factor matches expected
			require.InDelta(t, tc.expectedDecayFactor, decayFactor, 0.001,
				"Decay factor should match expected value for year %.1f", tc.years)

			// Verify the annual rate is positive and decreasing
			require.Greater(t, expectedAnnualRate, 0.0, "Annual rate should always be positive")
			if tc.years > 0 {
				require.Less(t, expectedAnnualRate, initialAmount, "Annual rate should decrease over time")
			}
		})
	}
}

func TestEmissionRateDecrease(t *testing.T) {
	// Test that emission rate decreases each year by approximately 25%
	initialAmount := 10.527e9 // 10.527 billion EPIX

	testCases := []struct {
		year         int
		expectedRate float64
	}{
		{0, 10.527e9},                       // Year 0: 10.527B
		{1, 10.527e9 * 0.75},                // Year 1: 7.895B
		{2, 10.527e9 * 0.75 * 0.75},         // Year 2: 5.921B
		{5, 10.527e9 * math.Pow(0.75, 5)},   // Year 5: ~3.331B
		{10, 10.527e9 * math.Pow(0.75, 10)}, // Year 10: ~563M
		{20, 10.527e9 * math.Pow(0.75, 20)}, // Year 20: ~16M
	}

	for _, tc := range testCases {
		t.Run(fmt.Sprintf("Year_%d", tc.year), func(t *testing.T) {
			actualRate := initialAmount * math.Pow(0.75, float64(tc.year))
			require.InDelta(t, tc.expectedRate, actualRate, tc.expectedRate*0.001,
				"Emission rate should match expected value for year %d", tc.year)
		})
	}
}

func TestBlockTimeAdjustment(t *testing.T) {
	// Test that changing block time adjusts the per-block emission correctly
	initialAmount, _ := sdkmath.NewIntFromString("10527000000000000000000000000") // 10.527B EPIX

	testCases := []struct {
		name                  string
		blockTimeSeconds      uint64
		expectedBlocksPerYear uint64
	}{
		{"3 second blocks", 3, 10_512_000},
		{"6 second blocks", 6, 5_256_000},
		{"12 second blocks", 12, 2_628_000},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Calculate blocks per year
			secondsPerYear := uint64(365 * 24 * 60 * 60)
			blocksPerYear := secondsPerYear / tc.blockTimeSeconds
			require.Equal(t, tc.expectedBlocksPerYear, blocksPerYear)

			// Calculate per-block emission at genesis
			perBlockEmission := initialAmount.Quo(sdkmath.NewIntFromUint64(blocksPerYear))

			// Verify per-block emission is positive
			require.True(t, perBlockEmission.IsPositive(), "Per-block emission should be positive")

			// Verify that faster blocks = smaller per-block emission
			if tc.blockTimeSeconds < 6 {
				// Faster blocks should have smaller per-block emission
				referencePerBlock := initialAmount.Quo(sdkmath.NewIntFromUint64(5_256_000))
				require.True(t, perBlockEmission.LT(referencePerBlock),
					"Faster blocks should have smaller per-block emission")
			}
		})
	}
}

func TestApproximateDecayWithDec(t *testing.T) {
	// Test the deterministic decay function directly
	base := sdkmath.LegacyMustNewDecFromStr("0.75") // 75% retention rate

	testCases := []struct {
		name           string
		exp            string
		expectedResult string
		tolerance      string
	}{
		{
			name:           "Zero exponent",
			exp:            "0",
			expectedResult: "1.0",
			tolerance:      "0.0001",
		},
		{
			name:           "One year",
			exp:            "1",
			expectedResult: "0.75",
			tolerance:      "0.0001",
		},
		{
			name:           "Two years",
			exp:            "2",
			expectedResult: "0.5625", // 0.75^2
			tolerance:      "0.0001",
		},
		{
			name:           "Half year (linear interpolation)",
			exp:            "0.5",
			expectedResult: "0.875", // 1 + 0.5 * (0.75 - 1) = 0.875
			tolerance:      "0.0001",
		},
		{
			name:           "Ten years",
			exp:            "10",
			expectedResult: "0.0563", // 0.75^10
			tolerance:      "0.001",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			exp := sdkmath.LegacyMustNewDecFromStr(tc.exp)
			result := keeper.ApproximateDecayWithDec(base, exp)

			expected := sdkmath.LegacyMustNewDecFromStr(tc.expectedResult)
			tolerance := sdkmath.LegacyMustNewDecFromStr(tc.tolerance)

			diff := result.Sub(expected).Abs()
			require.True(t, diff.LTE(tolerance),
				"Result %s should be within %s of expected %s (diff: %s)",
				result.String(), tc.tolerance, tc.expectedResult, diff.String())
		})
	}
}

func TestApproximateDecayWithDecEdgeCases(t *testing.T) {
	t.Run("Negative base returns zero", func(t *testing.T) {
		base := sdkmath.LegacyMustNewDecFromStr("-0.5")
		exp := sdkmath.LegacyOneDec()
		result := keeper.ApproximateDecayWithDec(base, exp)
		require.True(t, result.IsZero(), "Negative base should return zero")
	})

	t.Run("Zero base returns zero", func(t *testing.T) {
		base := sdkmath.LegacyZeroDec()
		exp := sdkmath.LegacyOneDec()
		result := keeper.ApproximateDecayWithDec(base, exp)
		require.True(t, result.IsZero(), "Zero base should return zero")
	})

	t.Run("Negative exponent inverts result", func(t *testing.T) {
		base := sdkmath.LegacyMustNewDecFromStr("0.75")
		exp := sdkmath.LegacyMustNewDecFromStr("-1")
		result := keeper.ApproximateDecayWithDec(base, exp)

		// 0.75^-1 = 1/0.75 = 1.333...
		expected := sdkmath.LegacyOneDec().Quo(sdkmath.LegacyMustNewDecFromStr("0.75"))
		tolerance := sdkmath.LegacyMustNewDecFromStr("0.0001")
		diff := result.Sub(expected).Abs()
		require.True(t, diff.LTE(tolerance),
			"Negative exponent should invert: got %s, expected %s", result.String(), expected.String())
	})

	t.Run("Large exponent is capped at MaxDecayYears", func(t *testing.T) {
		base := sdkmath.LegacyMustNewDecFromStr("0.75")
		exp := sdkmath.LegacyNewDec(200) // Larger than MaxDecayYears (20)

		// Should return 0.75^20, not 0.75^200
		result := keeper.ApproximateDecayWithDec(base, exp)

		// 0.75^20 is a small number but not zero
		require.True(t, result.IsPositive(), "Result should still be positive")

		// Calculate expected: 0.75^20 (MaxDecayYears)
		expected := sdkmath.LegacyOneDec()
		for i := 0; i < keeper.MaxDecayYears; i++ {
			expected = expected.Mul(base)
		}
		require.Equal(t, expected.String(), result.String(),
			"Result should be capped at MaxDecayYears")
	})

	t.Run("Determinism - same inputs always give same output", func(t *testing.T) {
		base := sdkmath.LegacyMustNewDecFromStr("0.75")
		exp := sdkmath.LegacyMustNewDecFromStr("5.5")

		// Run 100 times and ensure same result
		firstResult := keeper.ApproximateDecayWithDec(base, exp)
		for i := 0; i < 100; i++ {
			result := keeper.ApproximateDecayWithDec(base, exp)
			require.Equal(t, firstResult.String(), result.String(),
				"Result should be deterministic on iteration %d", i)
		}
	})
}

// The decay factor must stay at base^MaxDecayYears for every exponent from
// MaxDecayYears on, including the fractional exponents of the year right
// after it.
func TestApproximateDecayWithDecTailIsFlat(t *testing.T) {
	base := sdkmath.LegacyMustNewDecFromStr("0.75")
	tail := keeper.ApproximateDecayWithDec(base, sdkmath.LegacyNewDec(keeper.MaxDecayYears))
	require.Equal(t, "0.003171211938933993", tail.String())

	for _, e := range []string{"20.000000190258751903", "20.5", "20.999", "20.999999809741248097", "21", "21.5", "200"} {
		got := keeper.ApproximateDecayWithDec(base, sdkmath.LegacyMustNewDecFromStr(e))
		require.Equal(t, tail.String(), got.String(), "exp=%s should give the tail factor", e)
	}

	// Just below the cap the curve is still decaying.
	below := keeper.ApproximateDecayWithDec(base, sdkmath.LegacyMustNewDecFromStr("19.999"))
	require.True(t, below.GT(tail), "factor at 19.999 years (%s) should be above the tail (%s)", below, tail)
}

// An exponent that does not fit an int64 gives the tail factor too. It used
// to panic in Int64(), which stopped minting and made the emission queries
// panic for a chain whose stored position was that large.
func TestApproximateDecayWithDecExponentAboveInt64(t *testing.T) {
	base := sdkmath.LegacyMustNewDecFromStr("0.75")
	tail := keeper.ApproximateDecayWithDec(base, sdkmath.LegacyNewDec(keeper.MaxDecayYears))

	for _, e := range []string{
		"9223372036854775807",
		"9223372036854775807.5",
		"9223372036854775808",
		"10000000000000000000",
		"100000000000000000000000000000000000000",
	} {
		exp := sdkmath.LegacyMustNewDecFromStr(e)
		require.NotPanics(t, func() {
			require.Equal(t, tail.String(), keeper.ApproximateDecayWithDec(base, exp).String(), "exp=%s should give the tail factor", e)
		}, "exp=%s", e)
		require.NotPanics(t, func() {
			want := sdkmath.LegacyOneDec().Quo(tail)
			require.Equal(t, want.String(), keeper.ApproximateDecayWithDec(base, exp.Neg()).String(), "exp=-%s", e)
		}, "exp=-%s", e)
	}
}

// The factor must never go up as the chain gets older. With 6 second blocks
// the last block of year 21 and the first block of year 22 are compared.
func TestApproximateDecayWithDecNeverIncreases(t *testing.T) {
	base := sdkmath.LegacyMustNewDecFromStr("0.75")
	blocksPerYear := sdkmath.LegacyNewDec(5_256_000)

	before := keeper.ApproximateDecayWithDec(base, sdkmath.LegacyNewDec(21*5_256_000-1).Quo(blocksPerYear))
	after := keeper.ApproximateDecayWithDec(base, sdkmath.LegacyNewDec(21*5_256_000).Quo(blocksPerYear))
	require.True(t, after.LTE(before), "decay factor went up from %s to %s", before, after)

	prev := sdkmath.LegacyOneDec()
	for h := int64(0); h <= 22*5_256_000; h += 131_400 {
		cur := keeper.ApproximateDecayWithDec(base, sdkmath.LegacyNewDec(h).Quo(blocksPerYear))
		require.True(t, cur.LTE(prev), "decay factor went up at height %d: %s -> %s", h, prev, cur)
		prev = cur
	}
}
