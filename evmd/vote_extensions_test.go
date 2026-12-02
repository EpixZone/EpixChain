package evmd

import (
	"testing"

	"github.com/stretchr/testify/require"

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
