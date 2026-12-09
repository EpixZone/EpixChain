package types

import (
	"fmt"

	"cosmossdk.io/math"
)

// MaxEmissionYearsElapsed is the largest emission_years_elapsed a genesis may
// carry. The emission rate is constant from year 20 on, so a larger value has
// no use and is most likely a typo.
const MaxEmissionYearsElapsed = 1000

// NewGenesisState creates a new genesis state.
func NewGenesisState(params Params) *GenesisState {
	return &GenesisState{
		Params: params,
	}
}

// DefaultGenesisState returns a default genesis state.
func DefaultGenesisState() *GenesisState {
	return NewGenesisState(DefaultParams())
}

// Validate performs basic validation of genesis data returning an error for
// any failed validation criteria.
func (gs *GenesisState) Validate() error {
	if err := gs.Params.Validate(); err != nil {
		return fmt.Errorf("invalid params: %w", err)
	}

	if _, _, err := gs.GetEmissionPosition(); err != nil {
		return err
	}

	return nil
}

// GetEmissionPosition parses emission_years_elapsed. set is false when the
// field is empty, which means the genesis does not fix the position on the
// emission schedule.
func (gs *GenesisState) GetEmissionPosition() (years math.LegacyDec, set bool, err error) {
	if gs.EmissionYearsElapsed == "" {
		return years, false, nil
	}

	years, err = math.LegacyNewDecFromStr(gs.EmissionYearsElapsed)
	if err != nil {
		return years, false, fmt.Errorf("invalid emission years elapsed %q: %w", gs.EmissionYearsElapsed, err)
	}

	if years.IsNegative() {
		return years, false, fmt.Errorf("emission years elapsed cannot be negative: %s", years)
	}

	if years.GT(math.LegacyNewDec(MaxEmissionYearsElapsed)) {
		return years, false, fmt.Errorf("emission years elapsed cannot be above %d: %s", MaxEmissionYearsElapsed, years)
	}

	return years, true, nil
}
