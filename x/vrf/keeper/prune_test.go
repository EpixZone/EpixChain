package keeper_test

import (
	"encoding/binary"
	"time"

	"github.com/cosmos/evm/x/vrf/types"
)

// countBeacons returns how many beacons are stored.
func (s *KeeperTestSuite) countBeacons() int {
	n := 0
	s.keeper.IterateBeacons(s.ctx, func(types.RandomBeacon) bool {
		n++
		return false
	})
	return n
}

// endBlockAt runs EndBlock for the given height with header data derived
// from the height.
func (s *KeeperTestSuite) endBlockAt(height int64) {
	blockHash := make([]byte, 32)
	binary.BigEndian.PutUint64(blockHash, uint64(height)) //nolint:gosec // G115
	ctx := s.ctxWithBlock(height, make([]byte, 20), blockHash, nil, time.Unix(height, 0))
	s.Require().NoError(s.keeper.EndBlock(ctx))
}

func (s *KeeperTestSuite) TestPruneBeaconsBelow_BoundedPerCall() {
	total := uint64(types.MaxPrunedBeaconsPerBlock) + 250
	for h := uint64(1); h <= total; h++ {
		s.keeper.SetBeacon(s.ctx, makeBeacon(h))
	}

	// Everything is below the cutoff, but one call only removes the cap.
	s.keeper.PruneBeaconsBelow(s.ctx, total+1)
	s.Require().Equal(250, s.countBeacons())

	// The oldest go first.
	_, found := s.keeper.GetBeaconByHeight(s.ctx, uint64(types.MaxPrunedBeaconsPerBlock))
	s.Require().False(found, "the newest beacon of the first batch should be gone")
	_, found = s.keeper.GetBeaconByHeight(s.ctx, uint64(types.MaxPrunedBeaconsPerBlock)+1)
	s.Require().True(found, "the first beacon after the batch should remain")

	// The next call removes the rest.
	s.keeper.PruneBeaconsBelow(s.ctx, total+1)
	s.Require().Equal(0, s.countBeacons())
}

// A backlog far larger than the lookback window (lookback_blocks was lowered,
// or a genesis file carried many beacons) is removed over several blocks.
func (s *KeeperTestSuite) TestEndBlock_BacklogPrunedOverSeveralBlocks() {
	const backlog = 2500
	limit := types.MaxPrunedBeaconsPerBlock
	lookback := types.DefaultLookbackBlocks
	s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))

	for h := uint64(1); h <= backlog; h++ {
		s.keeper.SetBeacon(s.ctx, makeBeacon(h))
	}
	s.keeper.SetLatestHeight(s.ctx, backlog)

	// First block: one beacon added, the cap removed, oldest first.
	s.endBlockAt(backlog + 1)
	s.Require().Equal(backlog+1-limit, s.countBeacons())
	_, found := s.keeper.GetBeaconByHeight(s.ctx, uint64(limit))
	s.Require().False(found)
	_, found = s.keeper.GetBeaconByHeight(s.ctx, uint64(limit)+1)
	s.Require().True(found)

	// Later blocks finish the job, never removing more than the cap, and the
	// store ends up holding exactly the lookback window.
	height := int64(backlog + 1)
	blocks := 1
	for s.countBeacons() > int(lookback)+1 { //nolint:gosec // G115
		before := s.countBeacons()
		height++
		blocks++
		s.endBlockAt(height)
		s.Require().LessOrEqual(before+1-s.countBeacons(), limit)
		s.Require().Less(blocks, 10, "backlog should be gone within a few blocks")
	}
	s.Require().Equal(3, blocks)

	oldest := uint64(height) - lookback //nolint:gosec // G115
	_, found = s.keeper.GetBeaconByHeight(s.ctx, oldest-1)
	s.Require().False(found)
	_, found = s.keeper.GetBeaconByHeight(s.ctx, oldest)
	s.Require().True(found)

	// Back to normal: one in, one out.
	for i := 0; i < 5; i++ {
		height++
		s.endBlockAt(height)
		s.Require().Equal(int(lookback)+1, s.countBeacons()) //nolint:gosec // G115
	}
}
