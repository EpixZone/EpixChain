package vrf_test

import (
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	"github.com/cosmos/evm/x/vrf/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

// blockCtx returns a context for the given height with header data derived
// from the height.
func blockCtx(base sdk.Context, height int64) sdk.Context {
	hash := make([]byte, 32)
	hash[0], hash[1], hash[2] = byte(height), byte(height>>8), byte(height>>16) //nolint:gosec // G115: the low bytes are what is wanted
	return base.
		WithBlockHeader(cmtproto.Header{Height: height, ProposerAddress: make([]byte, 20), Time: time.Unix(1_700_000_000+height, 0)}).
		WithHeaderHash(hash)
}

// While the beacon is turned off, latestBeacon() must fail instead of
// returning the last beacon written before it was turned off.
func TestLatestBeacon_FailsWhileDisabled(t *testing.T) {
	p, k, testCtx := setupPrecompile(t)
	base := testCtx.Ctx
	latestMethod := p.Methods["latestBeacon"]
	getMethod := p.Methods["getBeacon"]

	latest := func(ctx sdk.Context) ([32]byte, uint64, error) {
		bz, err := p.LatestBeacon(ctx, &latestMethod, []interface{}{})
		if err != nil {
			return [32]byte{}, 0, err
		}
		out, err := latestMethod.Outputs.Unpack(bz)
		require.NoError(t, err)
		return out[0].([32]byte), out[1].(uint64), nil
	}
	get := func(ctx sdk.Context, height uint64) [32]byte {
		bz, err := p.GetBeacon(ctx, &getMethod, []interface{}{height})
		require.NoError(t, err)
		out, err := getMethod.Outputs.Unpack(bz)
		require.NoError(t, err)
		return out[0].([32]byte)
	}

	// Normal operation: the latest beacon follows the chain.
	require.NoError(t, k.SetParams(base, types.DefaultParams()))
	for h := int64(1); h <= 10; h++ {
		require.NoError(t, k.EndBlock(blockCtx(base, h)))
	}
	beacon10, height, err := latest(blockCtx(base, 11))
	require.NoError(t, err)
	require.Equal(t, uint64(10), height)
	require.NotEqual(t, [32]byte{}, beacon10)

	// A params update that only names lookback_blocks. "enabled" is a proto3
	// bool, so leaving it out means false and the beacon is turned off.
	authority := authtypes.NewModuleAddress("gov").String()
	var msg types.MsgUpdateParams
	require.NoError(t, moduletestutil.MakeTestEncodingConfig().Codec.UnmarshalJSON(
		[]byte(`{"authority":"`+authority+`","params":{"lookback_blocks":"512"}}`), &msg))
	require.NoError(t, msg.ValidateBasic())
	_, err = k.UpdateParams(base, &msg)
	require.NoError(t, err)
	require.False(t, k.GetParams(base).Enabled)

	// No beacon is written any more, and latestBeacon() says so.
	for h := int64(11); h <= 20; h++ {
		require.NoError(t, k.EndBlock(blockCtx(base, h)))
		_, _, err := latest(blockCtx(base, h+1))
		require.ErrorIs(t, err, types.ErrBeaconDisabled, "latestBeacon() at block %d", h+1)
	}

	// Stored heights stay readable, heights without a beacon read as zero.
	require.Equal(t, beacon10, get(blockCtx(base, 21), 10))
	require.Equal(t, [32]byte{}, get(blockCtx(base, 21), 15))

	// Turned on again: the next block writes a beacon and the call works.
	require.NoError(t, k.SetParams(base, types.DefaultParams()))
	require.NoError(t, k.EndBlock(blockCtx(base, 21)))
	beacon21, height, err := latest(blockCtx(base, 22))
	require.NoError(t, err)
	require.Equal(t, uint64(21), height)
	stored, found := k.GetBeaconByHeight(base, 21)
	require.True(t, found)
	require.Equal(t, stored.Beacon, hex.EncodeToString(beacon21[:]))
}

// The check for a disabled beacon must not change what latestBeacon() costs
// while the beacon is on: the call charges the same store reads as before.
func TestLatestBeacon_GasUnchangedWhileEnabled(t *testing.T) {
	p, k, testCtx := setupPrecompile(t)
	base := testCtx.Ctx
	method := p.Methods["latestBeacon"]

	gasUsed := func(run func(ctx sdk.Context)) uint64 {
		ctx := base.
			WithGasMeter(storetypes.NewGasMeter(1_000_000)).
			WithKVGasConfig(storetypes.KVGasConfig())
		run(ctx)
		return ctx.GasMeter().GasConsumed()
	}
	check := func(name string) {
		// Reading the latest beacon is all the call was charged for before.
		want := gasUsed(func(ctx sdk.Context) { k.GetLatestBeacon(ctx) })
		got := gasUsed(func(ctx sdk.Context) {
			_, err := p.LatestBeacon(ctx, &method, []interface{}{})
			require.NoError(t, err)
		})
		require.NotZero(t, want, name)
		require.Equal(t, want, got, name)
	}

	// No params stored: the defaults apply, as on a chain that never set them.
	check("no beacon, default params")

	require.NoError(t, k.EndBlock(blockCtx(base, 1)))
	check("one beacon, default params")

	require.NoError(t, k.SetParams(base, types.DefaultParams()))
	check("one beacon, stored params")
}
