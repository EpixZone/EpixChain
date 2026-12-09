package vrf

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"

	vrftypes "github.com/cosmos/evm/x/vrf/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// GetBeacon handles the getBeacon(blockHeight) view function.
// Returns the beacon as bytes32, or zero when no beacon is stored for the
// height. That is the case for the current block and later ones (a block's
// beacon is written at the end of that block), for heights older than the
// lookback window once they are pruned, and for blocks made while the beacon
// was turned off. Pruning removes at most MaxPrunedBeaconsPerBlock beacons
// per block and does not run while the beacon is off, so a height older than
// the window can still be stored and is then returned.
// Callers must read zero as "not available", never as a random value.
//
// The beacon of a past block is public. It must not decide anything the
// caller could still choose after that block was proposed.
func (p Precompile) GetBeacon(
	ctx sdk.Context,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("expected 1 argument, got %d", len(args))
	}

	height, ok := args[0].(uint64)
	if !ok {
		// Try *big.Int fallback
		if bi, ok2 := args[0].(*big.Int); ok2 {
			height = bi.Uint64()
		} else {
			return nil, fmt.Errorf("invalid argument type for blockHeight: %T", args[0])
		}
	}

	beacon, found := p.vrfKeeper.GetBeaconByHeight(ctx, height)
	if !found {
		// Return zero bytes32 if not found
		return method.Outputs.Pack([32]byte{})
	}

	beaconBytes, err := hexToBytes32(beacon.Beacon)
	if err != nil {
		return nil, err
	}

	return method.Outputs.Pack(beaconBytes)
}

// LatestBeacon handles the latestBeacon() view function.
// Returns the beacon as bytes32 and the block height. Inside a transaction
// this is the beacon of the previous block, which was public before the
// transaction was sent, so it cannot settle a choice made in the same
// transaction.
//
// It fails with ErrBeaconDisabled while governance has the beacon turned off.
// In that state no new beacon is written, so the stored latest beacon gets
// older every block and must not be handed out as the current one. getBeacon
// keeps answering for stored heights, so a caller that committed to a height
// before the beacon was turned off can still settle.
func (p Precompile) LatestBeacon(
	ctx sdk.Context,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	// The params read runs outside the caller's gas meter, so the call costs
	// the same gas as it did before this check existed.
	if !p.vrfKeeper.GetParams(ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())).Enabled {
		return nil, vrftypes.ErrBeaconDisabled
	}

	beacon, found := p.vrfKeeper.GetLatestBeacon(ctx)
	if !found {
		return method.Outputs.Pack([32]byte{}, uint64(0))
	}

	beaconBytes, err := hexToBytes32(beacon.Beacon)
	if err != nil {
		return nil, err
	}

	return method.Outputs.Pack(beaconBytes, beacon.Height)
}

// GetMultiBlockBeacon handles getMultiBlockBeacon(endHeight, blocks).
// It returns sha256 over the stored beacons of the given number of blocks
// ending at endHeight (each as its 64-character hex string, oldest first), or
// zero when one of them is not stored.
//
// The result is not harder to influence than getBeacon(endHeight). Every
// beacon already includes the one before it, and whoever shapes the block at
// endHeight sees all earlier beacons first, so that one party decides the
// result as much as it decides the last beacon alone.
func (p Precompile) GetMultiBlockBeacon(
	ctx sdk.Context,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("expected 2 arguments, got %d", len(args))
	}

	endHeight, ok := args[0].(uint64)
	if !ok {
		if bi, ok2 := args[0].(*big.Int); ok2 {
			endHeight = bi.Uint64()
		} else {
			return nil, fmt.Errorf("invalid argument type for endHeight: %T", args[0])
		}
	}

	blocks, ok := args[1].(uint64)
	if !ok {
		if bi, ok2 := args[1].(*big.Int); ok2 {
			blocks = bi.Uint64()
		} else {
			return nil, fmt.Errorf("invalid argument type for blocks: %T", args[1])
		}
	}

	if blocks == 0 || blocks > 256 {
		return nil, fmt.Errorf("blocks must be between 1 and 256")
	}
	if endHeight < blocks {
		return nil, fmt.Errorf("endHeight must be >= blocks")
	}

	startHeight := endHeight - blocks + 1

	// Hash all beacons in the range together
	h := sha256.New()
	for height := startHeight; height <= endHeight; height++ {
		beacon, found := p.vrfKeeper.GetBeaconByHeight(ctx, height)
		if !found {
			return method.Outputs.Pack([32]byte{})
		}
		h.Write([]byte(beacon.Beacon))
	}

	var result [32]byte
	copy(result[:], h.Sum(nil))
	return method.Outputs.Pack(result)
}

// hexToBytes32 converts a 64-char hex string to a [32]byte array
func hexToBytes32(hexStr string) ([32]byte, error) {
	var result [32]byte
	if len(hexStr) != 64 {
		return result, fmt.Errorf("expected 64-char hex string, got %d chars", len(hexStr))
	}
	decoded, err := hex.DecodeString(hexStr)
	if err != nil {
		return result, err
	}
	copy(result[:], decoded)
	return result, nil
}
