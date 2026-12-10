package types

import (
	"fmt"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// SecondsPerYear is the number of seconds in a (non-leap) year. It is used to
// derive blocks per year from BlockTimeSeconds, so BlockTimeSeconds must never
// exceed it or the derived blocks-per-year would be zero.
const SecondsPerYear uint64 = 365 * 24 * 60 * 60 // 31,536,000

// DefaultParams returns default parameters
func DefaultParams() Params {
	// 10.527B EPIX in aepix (18 decimals): 10.527 * 10^9 * 10^18 = 10.527 * 10^27
	initialAnnualMintAmount, ok := math.NewIntFromString("10527000000000000000000000000")
	if !ok {
		panic("invalid initial annual mint amount")
	}
	// 42B EPIX in aepix (18 decimals): 42 * 10^9 * 10^18 = 42 * 10^27
	maxSupply, ok := math.NewIntFromString("42000000000000000000000000000")
	if !ok {
		panic("invalid max supply")
	}
	// 1M EPIX in aepix (18 decimals): 1 * 10^6 * 10^18 = 10^24
	minValidatorSelfDelegation, ok := math.NewIntFromString("1000000000000000000000000")
	if !ok {
		panic("invalid min validator self delegation")
	}

	return Params{
		MintDenom:                  "aepix", // Extended precision denomination
		InitialAnnualMintAmount:    initialAnnualMintAmount,
		AnnualReductionRate:        math.LegacyMustNewDecFromStr("0.25"), // 25% annual reduction
		BlockTimeSeconds:           6,                                    // 6 second blocks
		MaxSupply:                  maxSupply,
		CommunityPoolRate:          math.LegacyMustNewDecFromStr("0.02"), // 2% to community pool
		StakingRewardsRate:         math.LegacyMustNewDecFromStr("0.98"), // 98% to staking rewards
		MinValidatorSelfDelegation: minValidatorSelfDelegation,           // 1M EPIX minimum to create validator
	}
}

// Validate validates the set of params
func (p Params) Validate() error {
	if err := validateMintDenom(p.MintDenom); err != nil {
		return err
	}
	if err := validateInitialAnnualMintAmount(p.InitialAnnualMintAmount); err != nil {
		return err
	}
	if err := validateAnnualReductionRate(p.AnnualReductionRate); err != nil {
		return err
	}
	if err := validateBlockTimeSeconds(p.BlockTimeSeconds); err != nil {
		return err
	}
	if err := validateMaxSupply(p.MaxSupply); err != nil {
		return err
	}
	if err := validateCommunityPoolRate(p.CommunityPoolRate); err != nil {
		return err
	}
	if err := validateStakingRewardsRate(p.StakingRewardsRate); err != nil {
		return err
	}
	if err := validateMinValidatorSelfDelegation(p.MinValidatorSelfDelegation); err != nil {
		return err
	}

	// The yearly emission can never be larger than the whole supply cap. This
	// catches extra digits typed into initial_annual_mint_amount.
	if p.InitialAnnualMintAmount.GT(p.MaxSupply) {
		return fmt.Errorf(
			"initial annual mint amount (%s) cannot exceed max supply (%s)",
			p.InitialAnnualMintAmount, p.MaxSupply,
		)
	}

	// Validate that distribution rates sum to exactly 1.0
	totalRate := p.CommunityPoolRate.Add(p.StakingRewardsRate)
	if !totalRate.Equal(math.LegacyOneDec()) {
		return fmt.Errorf(
			"community pool rate (%s) + staking rewards rate (%s) must equal 1.0, got %s",
			p.CommunityPoolRate, p.StakingRewardsRate, totalRate,
		)
	}

	return nil
}

func validateMintDenom(i interface{}) error {
	v, ok := i.(string)
	if !ok {
		return fmt.Errorf("invalid parameter type: %T", i)
	}

	return sdk.ValidateDenom(v)
}

func validateInitialAnnualMintAmount(i interface{}) error {
	v, ok := i.(math.Int)
	if !ok {
		return fmt.Errorf("invalid parameter type: %T", i)
	}

	if v.IsNil() {
		return fmt.Errorf("initial annual mint amount cannot be nil")
	}

	// Zero is what a field left out of a MsgUpdateParams arrives as, so it is
	// rejected. Use 1 to switch emission off: it rounds to nothing per block.
	if !v.IsPositive() {
		return fmt.Errorf("initial annual mint amount must be positive: %s", v)
	}

	return nil
}

func validateAnnualReductionRate(i interface{}) error {
	v, ok := i.(math.LegacyDec)
	if !ok {
		return fmt.Errorf("invalid parameter type: %T", i)
	}

	if v.IsNil() {
		return fmt.Errorf("annual reduction rate cannot be nil")
	}

	if v.IsNegative() {
		return fmt.Errorf("annual reduction rate cannot be negative: %s", v)
	}

	if v.GTE(math.LegacyOneDec()) {
		return fmt.Errorf("annual reduction rate must be less than 1: %s", v)
	}

	return nil
}

func validateBlockTimeSeconds(i interface{}) error {
	v, ok := i.(uint64)
	if !ok {
		return fmt.Errorf("invalid parameter type: %T", i)
	}

	if v == 0 {
		return fmt.Errorf("block time seconds cannot be zero")
	}

	if v > SecondsPerYear {
		return fmt.Errorf("block time seconds cannot exceed %d (one year): %d", SecondsPerYear, v)
	}

	return nil
}

func validateMaxSupply(i interface{}) error {
	v, ok := i.(math.Int)
	if !ok {
		return fmt.Errorf("invalid parameter type: %T", i)
	}

	if v.IsNil() {
		return fmt.Errorf("max supply cannot be nil")
	}

	// Zero is what a field left out of a MsgUpdateParams arrives as, so it is
	// rejected.
	if !v.IsPositive() {
		return fmt.Errorf("max supply must be positive: %s", v)
	}

	return nil
}

func validateCommunityPoolRate(i interface{}) error {
	v, ok := i.(math.LegacyDec)
	if !ok {
		return fmt.Errorf("invalid parameter type: %T", i)
	}

	if v.IsNil() {
		return fmt.Errorf("community pool rate cannot be nil")
	}

	if v.IsNegative() {
		return fmt.Errorf("community pool rate cannot be negative: %s", v)
	}

	if v.GT(math.LegacyOneDec()) {
		return fmt.Errorf("community pool rate cannot be greater than 1: %s", v)
	}

	return nil
}

func validateStakingRewardsRate(i interface{}) error {
	v, ok := i.(math.LegacyDec)
	if !ok {
		return fmt.Errorf("invalid parameter type: %T", i)
	}

	if v.IsNil() {
		return fmt.Errorf("staking rewards rate cannot be nil")
	}

	if v.IsNegative() {
		return fmt.Errorf("staking rewards rate cannot be negative: %s", v)
	}

	if v.GT(math.LegacyOneDec()) {
		return fmt.Errorf("staking rewards rate cannot be greater than 1: %s", v)
	}

	return nil
}

func validateMinValidatorSelfDelegation(i interface{}) error {
	v, ok := i.(math.Int)
	if !ok {
		return fmt.Errorf("invalid parameter type: %T", i)
	}

	if v.IsNil() {
		return fmt.Errorf("min validator self delegation cannot be nil")
	}

	// Zero is what a field left out of a MsgUpdateParams arrives as, so it is
	// rejected. Use 1 for no real minimum: staking already requires a
	// positive min_self_delegation.
	if !v.IsPositive() {
		return fmt.Errorf("min validator self delegation must be positive: %s", v)
	}

	return nil
}

// String implements the Stringer interface.
func (p Params) String() string {
	return fmt.Sprintf(`Mint Params:
  Mint Denom:                    %s
  Initial Annual Mint Amount:    %s
  Annual Reduction Rate:         %s
  Block Time Seconds:            %d
  Max Supply:                    %s
  Community Pool Rate:           %s
  Staking Rewards Rate:          %s
  Min Validator Self Delegation: %s`,
		p.MintDenom, p.InitialAnnualMintAmount, p.AnnualReductionRate, p.BlockTimeSeconds,
		p.MaxSupply, p.CommunityPoolRate, p.StakingRewardsRate, p.MinValidatorSelfDelegation,
	)
}
