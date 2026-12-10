package evmd

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	abci "github.com/cometbft/cometbft/abci/types"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	testconstants "github.com/cosmos/evm/testutil/constants"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	vrftypes "github.com/cosmos/evm/x/vrf/types"
	xidtypes "github.com/cosmos/evm/x/xid/types"
)

// The VRF beacon a vote extension carries is
// accepted only when it is the chain's latest beacon at its height, so the
// extensions a block carries attest the beacon. An extension without one
// (an older validator binary) is still accepted.
func TestVrfBeaconAcceptable(t *testing.T) {
	latest := vrftypes.RandomBeacon{Height: 41, Beacon: "aa11"}
	ext := func(beacon string, height uint64) xidtypes.AttestationVoteExtension {
		return xidtypes.AttestationVoteExtension{Height: 42, Digest: "d", VrfBeacon: beacon, VrfBeaconHeight: height}
	}
	require.True(t, vrfBeaconAcceptable(ext("", 0), latest, true), "no beacon")
	require.True(t, vrfBeaconAcceptable(ext("", 0), vrftypes.RandomBeacon{}, false), "no beacon, x/vrf disabled")
	require.True(t, vrfBeaconAcceptable(ext("aa11", 41), latest, true), "the latest beacon")
	require.False(t, vrfBeaconAcceptable(ext("bb22", 41), latest, true), "another beacon at the height")
	require.False(t, vrfBeaconAcceptable(ext("aa11", 40), latest, true), "the beacon at another height")
	require.False(t, vrfBeaconAcceptable(ext("", 41), latest, true), "a height without a beacon")
	require.False(t, vrfBeaconAcceptable(ext("aa11", 41), vrftypes.RandomBeacon{}, false), "a beacon the chain does not have")
}

// The new fields survive the protobuf round trip a light client performs on
// the signed extension bytes.
func TestAttestationVoteExtensionCarriesTheBeacon(t *testing.T) {
	ext := xidtypes.AttestationVoteExtension{Height: 42, BlockTime: 7, Digest: "d", VrfBeacon: "aa11", VrfBeaconHeight: 41}
	bz, err := ext.Marshal()
	require.NoError(t, err)
	var decoded xidtypes.AttestationVoteExtension
	require.NoError(t, decoded.Unmarshal(bz))
	require.Equal(t, ext, decoded)
	// An older verifier's view: the same bytes without the new fields still
	// decode, and the fields it knows are unchanged.
	legacy := xidtypes.AttestationVoteExtension{Height: 42, BlockTime: 7, Digest: "d"}
	legacyBz, err := legacy.Marshal()
	require.NoError(t, err)
	require.Equal(t, legacyBz, bz[:len(legacyBz)], "the new fields are appended after the old ones")
}

// A validator set hash is accepted when absent (an older validator binary) or
// 32 bytes long. Its value is not compared: a client counts the voting power
// behind each value.
func TestNextValidatorsHashAcceptable(t *testing.T) {
	ext := func(hash []byte) xidtypes.AttestationVoteExtension {
		return xidtypes.AttestationVoteExtension{Height: 42, Digest: "d", NextValidatorsHash: hash}
	}
	require.True(t, nextValidatorsHashAcceptable(ext(nil)), "no hash")
	require.True(t, nextValidatorsHashAcceptable(ext(bytes.Repeat([]byte{0xab}, 32))), "a 32 byte hash")
	require.False(t, nextValidatorsHashAcceptable(ext(bytes.Repeat([]byte{0xab}, 31))), "a short hash")
	require.False(t, nextValidatorsHashAcceptable(ext(bytes.Repeat([]byte{0xab}, 33))), "a long hash")
	require.False(t, nextValidatorsHashAcceptable(ext(bytes.Repeat([]byte{0xab}, 4096))), "padding")
}

// The validator set hash survives the protobuf round trip a client performs on
// the signed extension bytes, and is appended after the older fields.
func TestAttestationVoteExtensionCarriesTheNextValidatorSet(t *testing.T) {
	hash := bytes.Repeat([]byte{0x5a}, 32)
	ext := xidtypes.AttestationVoteExtension{
		Height: 42, BlockTime: 7, Digest: "d", VrfBeacon: "aa11", VrfBeaconHeight: 41, NextValidatorsHash: hash,
	}
	bz, err := ext.Marshal()
	require.NoError(t, err)
	var decoded xidtypes.AttestationVoteExtension
	require.NoError(t, decoded.Unmarshal(bz))
	require.Equal(t, ext, decoded)

	before := ext
	before.NextValidatorsHash = nil
	beforeBz, err := before.Marshal()
	require.NoError(t, err)
	require.Equal(t, beforeBz, bz[:len(beforeBz)], "the new field is appended after the old ones")
	// Field 9, length-delimited, 32 bytes: what a hand-written decoder reads.
	require.Equal(t, append([]byte{0x4a, 0x20}, hash...), bz[len(beforeBz):])
}

// ExtendVote copies the header's NextValidatorsHash into the signed extension,
// and VerifyVoteExtension accepts that extension and one from a validator on
// the previous binary, which carries no hash.
func TestExtendVoteCarriesTheNextValidatorsHash(t *testing.T) {
	configurator := evmtypes.NewEVMConfigurator()
	configurator.ResetTestConfig()
	t.Cleanup(configurator.ResetTestConfig)

	chainID := testconstants.ExampleChainID
	app := Setup(t, chainID.ChainID, chainID.EVMChainID)

	const height = 7
	ctx := app.NewContextLegacy(false, cmtproto.Header{Height: height, ChainID: chainID.ChainID})
	app.XIDKeeper.SetStateDigest(ctx, xidtypes.StateDigest{Digest: "d1", Height: height - 1})

	nextSet := bytes.Repeat([]byte{0x77}, 32)
	resp, err := app.extendVoteHandler()(ctx, &abci.RequestExtendVote{
		Height:             height,
		Time:               time.Unix(1_800_000_000, 0),
		NextValidatorsHash: nextSet,
	})
	require.NoError(t, err)

	var ext xidtypes.AttestationVoteExtension
	require.NoError(t, ext.Unmarshal(resp.VoteExtension))
	require.Equal(t, uint64(height), ext.Height)
	require.Equal(t, "d1", ext.Digest)
	require.Equal(t, nextSet, ext.NextValidatorsHash)

	verify := func(extension []byte) abci.ResponseVerifyVoteExtension_VerifyStatus {
		res, err := app.verifyVoteExtensionHandler()(ctx, &abci.RequestVerifyVoteExtension{
			Height:        height,
			VoteExtension: extension,
		})
		require.NoError(t, err)
		return res.Status
	}
	require.Equal(t, abci.ResponseVerifyVoteExtension_ACCEPT, verify(resp.VoteExtension))

	// A validator on the previous binary: the same extension without the hash.
	previous := ext
	previous.NextValidatorsHash = nil
	previousBz, err := previous.Marshal()
	require.NoError(t, err)
	require.Equal(t, abci.ResponseVerifyVoteExtension_ACCEPT, verify(previousBz))

	// A hash of the wrong length is refused.
	malformed := ext
	malformed.NextValidatorsHash = nextSet[:31]
	malformedBz, err := malformed.Marshal()
	require.NoError(t, err)
	require.Equal(t, abci.ResponseVerifyVoteExtension_REJECT, verify(malformedBz))
}

// While x/vrf is disabled the stored latest beacon is an old one, so
// ExtendVote must leave it out of the signed extension. Peers still accept
// such an extension, and it comes back once the module is enabled again.
func TestExtendVoteLeavesOutTheBeaconWhileVrfIsDisabled(t *testing.T) {
	configurator := evmtypes.NewEVMConfigurator()
	configurator.ResetTestConfig()
	t.Cleanup(configurator.ResetTestConfig)

	chainID := testconstants.ExampleChainID
	app := Setup(t, chainID.ChainID, chainID.EVMChainID)

	const height = 9
	ctx := app.NewContextLegacy(false, cmtproto.Header{Height: height, ChainID: chainID.ChainID})
	app.XIDKeeper.SetStateDigest(ctx, xidtypes.StateDigest{Digest: "d1", Height: height - 1})
	app.VRFKeeper.SetBeacon(ctx, vrftypes.RandomBeacon{Height: height - 1, Beacon: "aa11"})
	app.VRFKeeper.SetLatestHeight(ctx, height-1)

	extend := func() xidtypes.AttestationVoteExtension {
		resp, err := app.extendVoteHandler()(ctx, &abci.RequestExtendVote{Height: height, Time: time.Unix(1_800_000_000, 0)})
		require.NoError(t, err)
		var ext xidtypes.AttestationVoteExtension
		require.NoError(t, ext.Unmarshal(resp.VoteExtension))
		res, err := app.verifyVoteExtensionHandler()(ctx, &abci.RequestVerifyVoteExtension{Height: height, VoteExtension: resp.VoteExtension})
		require.NoError(t, err)
		require.Equal(t, abci.ResponseVerifyVoteExtension_ACCEPT, res.Status)
		return ext
	}

	params := app.VRFKeeper.GetParams(ctx)
	require.True(t, params.Enabled)
	ext := extend()
	require.Equal(t, "aa11", ext.VrfBeacon)
	require.Equal(t, uint64(height-1), ext.VrfBeaconHeight)

	params.Enabled = false
	require.NoError(t, app.VRFKeeper.SetParams(ctx, params))
	ext = extend()
	require.Empty(t, ext.VrfBeacon)
	require.Zero(t, ext.VrfBeaconHeight)
	require.Equal(t, "d1", ext.Digest, "the xID digest is still attested")

	params.Enabled = true
	require.NoError(t, app.VRFKeeper.SetParams(ctx, params))
	require.Equal(t, "aa11", extend().VrfBeacon)
}
