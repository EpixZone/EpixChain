package keeper

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	"github.com/cosmos/evm/x/vrf/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// EndBlock computes and stores the beacon of the current block.
//
//	beacon[N] = sha256(beacon[N-1] || blockHash[N] || proposer[N] || blockTime[N])
//
// The hash input is the plain concatenation, with no separators, of these
// ASCII strings: the previous beacon as 64 lowercase hex characters (empty
// for the first beacon), the block hash as lowercase hex, the proposer's
// consensus address as a bech32 string, and the block time as decimal Unix
// seconds. beacon[N-1] stands for the latest stored beacon, which is the one
// of block N-1 unless the beacon was turned off in between.
//
// header.DataHash is written into the hash as well, but baseapp does not fill
// that field in the header it hands to modules, so it is always empty and adds
// nothing. The transactions still reach the beacon through the block hash,
// which commits to them. The proposer and the block time are covered by the
// block hash too.
//
// The beacon is a hash of public block header data. It is not the output of a
// verifiable random function: there is no secret key and no proof. So:
//   - The proposer of block N chooses the transactions and their order. It
//     can build many versions of the block and propose the one whose beacon
//     it likes best.
//   - Any other validator can influence beacon[N] too. Its precommit for
//     block N-1 (timestamp, signature and vote extension) is carried by
//     block N and changes the block hash and the block time.
//   - A user can influence it by getting a transaction into block N.
//   - Nothing about it is secret. Everyone can compute beacon[N] as soon as
//     block N is proposed, and most of its inputs are known before that.
//
// Do not let the beacon decide anything a validator could profit from. See
// precompiles/vrf/README.md for what it can be used for.
func (k Keeper) EndBlock(ctx sdk.Context) error {
	params := k.GetParams(ctx)
	if !params.Enabled {
		return nil
	}

	height := uint64(ctx.BlockHeight()) //nolint:gosec // G115

	// Get previous beacon (empty string for genesis block)
	prevBeacon := ""
	if prev, found := k.GetLatestBeacon(ctx); found {
		prevBeacon = prev.Beacon
	}

	// Compute new beacon from block data. header.DataHash is always empty
	// here (see above). It stays in the hash so the formula is unchanged.
	header := ctx.BlockHeader()
	proposer := sdk.ConsAddress(header.ProposerAddress).String()
	blockHash := hex.EncodeToString(ctx.HeaderHash())
	blockTime := strconv.FormatInt(ctx.BlockTime().Unix(), 10)
	dataHash := hex.EncodeToString(header.DataHash)

	h := sha256.New()
	h.Write([]byte(prevBeacon))
	h.Write([]byte(blockHash))
	h.Write([]byte(proposer))
	h.Write([]byte(blockTime))
	h.Write([]byte(dataHash))
	beacon := hex.EncodeToString(h.Sum(nil))

	record := types.RandomBeacon{
		Height:    height,
		Beacon:    beacon,
		Proposer:  proposer,
		Timestamp: ctx.BlockTime().Unix(),
	}
	k.SetBeacon(ctx, record)
	k.SetLatestHeight(ctx, height)

	// Prune old beacons beyond the lookback window
	if height > params.LookbackBlocks {
		k.PruneBeaconsBelow(ctx, height-params.LookbackBlocks)
	}

	return nil
}
