package types

import "fmt"

const (
	DefaultLookbackBlocks uint64 = 256

	// MaxLookbackBlocks is the largest lookback_blocks value accepted. One
	// beacon is stored per block and pruning only starts once the chain is
	// higher than the lookback, so a value far above the chain height would
	// keep every beacon forever. The precompile never reads more than 256
	// beacons in one call.
	MaxLookbackBlocks uint64 = 100_000

	// MaxPrunedBeaconsPerBlock is the most beacons one EndBlock deletes. In
	// normal operation one beacon expires per block. After lookback_blocks is
	// lowered, or after a genesis import with many beacons, the backlog is
	// removed over several blocks instead of in one slow block.
	MaxPrunedBeaconsPerBlock = 1000
)

// DefaultParams returns the default VRF module params
func DefaultParams() Params {
	return Params{
		Enabled:        true,
		LookbackBlocks: DefaultLookbackBlocks,
	}
}

// Validate performs basic validation of VRF params
func (p Params) Validate() error {
	if p.LookbackBlocks == 0 {
		return fmt.Errorf("lookback_blocks must be greater than 0")
	}
	if p.LookbackBlocks > MaxLookbackBlocks {
		return fmt.Errorf("lookback_blocks must be at most %d", MaxLookbackBlocks)
	}
	return nil
}
