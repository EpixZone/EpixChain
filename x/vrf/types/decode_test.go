package types_test

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/vrf/types"
)

// A string field (field 2) whose length varint is 1<<63. As an int that is
// MinInt64, so the end index of the string is negative.
var hugeStringLen = []byte{0x12, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01}

// A nested message (field 1) whose length varint is MaxInt64. The length is
// positive, but adding it to the read position wraps to a negative index.
var hugeMsgLen = []byte{0x0a, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f}

// decoders lists every decoder of the package, so each input is tried on all
// of them.
var decoders = map[string]func([]byte) error{
	"RandomBeacon":              func(bz []byte) error { return new(types.RandomBeacon).Unmarshal(bz) },
	"Params":                    func(bz []byte) error { return new(types.Params).Unmarshal(bz) },
	"GenesisState":              func(bz []byte) error { return new(types.GenesisState).Unmarshal(bz) },
	"QueryGetBeaconRequest":     func(bz []byte) error { return new(types.QueryGetBeaconRequest).Unmarshal(bz) },
	"QueryGetBeaconResponse":    func(bz []byte) error { return new(types.QueryGetBeaconResponse).Unmarshal(bz) },
	"QueryLatestBeaconResponse": func(bz []byte) error { return new(types.QueryLatestBeaconResponse).Unmarshal(bz) },
	"QueryParamsResponse":       func(bz []byte) error { return new(types.QueryParamsResponse).Unmarshal(bz) },
	"MsgUpdateParams":           func(bz []byte) error { return new(types.MsgUpdateParams).Unmarshal(bz) },
}

// wrap puts bz into a length-delimited field with the given one-byte tag.
func wrap(tag byte, bz []byte) []byte {
	return append([]byte{tag, byte(len(bz))}, bz...) //nolint:gosec // G115: test payloads are under 128 bytes
}

func TestUnmarshalRejectsOverflowingLengths(t *testing.T) {
	proposerLen := append([]byte{0x1a}, hugeStringLen[1:]...)

	testCases := []struct {
		name    string
		decoder string
		input   []byte
	}{
		{"beacon string length", "RandomBeacon", hugeStringLen},
		{"proposer string length", "RandomBeacon", proposerLen},
		{"genesis params length", "GenesisState", hugeMsgLen},
		{"genesis beacons length", "GenesisState", append([]byte{0x12}, hugeMsgLen[1:]...)},
		{"genesis beacon with bad string length", "GenesisState", wrap(0x12, hugeStringLen)},
		{"get beacon response length", "QueryGetBeaconResponse", hugeMsgLen},
		{"get beacon response with bad string length", "QueryGetBeaconResponse", wrap(0x0a, hugeStringLen)},
		{"latest beacon response length", "QueryLatestBeaconResponse", hugeMsgLen},
		{"latest beacon response with bad string length", "QueryLatestBeaconResponse", wrap(0x0a, proposerLen)},
		{"params response length", "QueryParamsResponse", hugeMsgLen},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var err error
			require.NotPanics(t, func() { err = decoders[tc.decoder](tc.input) })
			require.Error(t, err)
		})
	}
}

// A varint has at most 10 bytes. A longer one used to be read with its upper
// bytes dropped, and field number 0 used to be skipped as an unknown field.
// Generated gogoproto code refuses both, and so do these decoders now.
func TestUnmarshalRejectsLongVarintsAndTagZero(t *testing.T) {
	// long writes a value below 128 as a varint of 11 bytes.
	long := func(v byte) []byte {
		return []byte{0x80 | v, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x00}
	}
	// A valid message of two bytes for the nested fields: field 1 = 1, which
	// is a height in RandomBeacon and enabled in Params.
	nested := []byte{0x08, 0x01}
	join := func(parts ...[]byte) []byte {
		var out []byte
		for _, part := range parts {
			out = append(out, part...)
		}
		return out
	}

	testCases := []struct {
		name    string
		decoder string
		input   []byte
	}{
		{"11-byte tag", "RandomBeacon", join(long(0x08), []byte{0x01})},
		{"11-byte tag", "Params", join(long(0x08), []byte{0x01})},
		{"11-byte tag", "GenesisState", join(long(0x0a), []byte{0x02}, nested)},
		{"11-byte varint value", "RandomBeacon", join([]byte{0x08}, long(1))},
		{"11-byte string length", "RandomBeacon", join([]byte{0x12}, long(1), []byte{'a'})},
		{"11-byte varint value", "Params", join([]byte{0x10}, long(1))},
		{"11-byte params length", "GenesisState", join([]byte{0x0a}, long(2), nested)},
		{"11-byte beacon length", "GenesisState", join([]byte{0x12}, long(2), nested)},
		{"11-byte varint in an unknown field", "RandomBeacon", join([]byte{0x78}, long(1))},
		{"11-byte length of an unknown field", "Params", join([]byte{0x7a}, long(1), []byte{0x00})},
		{"11-byte varint value", "QueryGetBeaconRequest", join([]byte{0x08}, long(1))},
		{"11-byte varint in an unknown field", "QueryGetBeaconRequest", join([]byte{0x78}, long(1))},
		{"11-byte length of an unknown field", "QueryGetBeaconRequest", join([]byte{0x7a}, long(1), []byte{0x00})},
		{"11-byte beacon length", "QueryGetBeaconResponse", join([]byte{0x0a}, long(2), nested)},
		{"11-byte beacon length", "QueryLatestBeaconResponse", join([]byte{0x0a}, long(2), nested)},
		{"11-byte params length", "QueryParamsResponse", join([]byte{0x0a}, long(2), nested)},
		{"tag 0", "RandomBeacon", []byte{0x00, 0x00}},
		{"tag 0", "Params", []byte{0x00, 0x00}},
		{"tag 0", "GenesisState", []byte{0x00, 0x00}},
		{"tag 0", "QueryGetBeaconRequest", []byte{0x00, 0x00}},
		{"tag 0", "QueryGetBeaconResponse", []byte{0x00, 0x00}},
		{"tag 0", "QueryLatestBeaconResponse", []byte{0x00, 0x00}},
		{"tag 0", "QueryParamsResponse", []byte{0x00, 0x00}},
		// The generated decoder already refused these.
		{"11-byte string length", "MsgUpdateParams", join([]byte{0x0a}, long(1), []byte{'a'})},
		{"tag 0", "MsgUpdateParams", []byte{0x00, 0x00}},
	}

	for _, tc := range testCases {
		t.Run(tc.decoder+" "+tc.name, func(t *testing.T) {
			var err error
			require.NotPanics(t, func() { err = decoders[tc.decoder](tc.input) })
			require.Error(t, err)
		})
	}

	// A 10-byte varint is still read, and valid messages still decode.
	maxVarint := []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01}
	var beacon types.RandomBeacon
	require.NoError(t, beacon.Unmarshal(append([]byte{0x08}, maxVarint...)))
	require.Equal(t, uint64(1<<64-1), beacon.Height)
	for _, bz := range validEncodings(t) {
		decoded := 0
		for _, decode := range decoders {
			if decode(bz) == nil {
				decoded++
			}
		}
		require.NotZero(t, decoded, "%x", bz)
	}
}

// validEncodings returns well-formed messages to start mutating from.
func validEncodings(tb testing.TB) [][]byte {
	tb.Helper()
	beacon := types.RandomBeacon{
		Height:    1234567,
		Beacon:    strings.Repeat("ab", 32),
		Proposer:  "epixvalcons1qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq",
		Timestamp: 1700000000,
	}
	params := types.Params{Enabled: true, LookbackBlocks: 256}
	genesis := types.GenesisState{Params: params, Beacons: []types.RandomBeacon{beacon, beacon}}

	var out [][]byte
	for _, m := range []interface{ Marshal() ([]byte, error) }{
		&beacon,
		&params,
		&genesis,
		&types.QueryGetBeaconRequest{Height: 99},
		&types.QueryGetBeaconResponse{Beacon: &beacon},
		&types.QueryLatestBeaconResponse{Beacon: &beacon},
		&types.QueryParamsResponse{Params: params},
		&types.MsgUpdateParams{Authority: "epix1authority", Params: params},
	} {
		bz, err := m.Marshal()
		require.NoError(tb, err)
		out = append(out, bz)
	}
	return out
}

// TestUnmarshalMutatedInputNeverPanics feeds every decoder with truncated and
// randomly changed copies of valid messages. Errors are fine, panics are not.
func TestUnmarshalMutatedInputNeverPanics(t *testing.T) {
	seeds := append(validEncodings(t),
		hugeStringLen,
		hugeMsgLen,
		[]byte{0x08},                         // varint cut short
		[]byte{0x09, 0x01},                   // fixed64 past the end
		[]byte{0x1b, 0x12, 0xff, 0xff, 0x7f}, // open group with a long field inside
		[]byte{0x0c},                         // end group without a start
	)
	// Bytes that tend to hit length and varint edge cases.
	special := []byte{0x00, 0x01, 0x0a, 0x12, 0x1a, 0x7f, 0x80, 0xff}

	tryAll := func(input []byte) {
		for name, decode := range decoders {
			require.NotPanics(t, func() { _ = decode(input) }, "%s on %x", name, input)
		}
	}

	rng := rand.New(rand.NewSource(1))
	for _, seed := range seeds {
		for cut := 0; cut <= len(seed); cut++ {
			tryAll(seed[:cut])
		}
		for i := 0; i < 2000; i++ {
			mutated := append([]byte{}, seed...)
			for n := 1 + rng.Intn(4); n > 0; n-- {
				pos := rng.Intn(len(mutated))
				if rng.Intn(2) == 0 {
					mutated[pos] = special[rng.Intn(len(special))]
				} else {
					mutated[pos] = byte(rng.Intn(256)) //nolint:gosec // G115: Intn(256) fits a byte
				}
			}
			// Sometimes splice an overflowing length into the message.
			if rng.Intn(8) == 0 {
				pos := rng.Intn(len(mutated))
				mutated = append(mutated[:pos:pos], append(append([]byte{}, hugeStringLen...), mutated[pos:]...)...)
			}
			tryAll(mutated)
		}
	}
}

// FuzzUnmarshal runs its seed corpus as part of the normal tests, and can be
// run longer with: go test ./x/vrf/types -run '^$' -fuzz FuzzUnmarshal
func FuzzUnmarshal(f *testing.F) {
	for _, seed := range validEncodings(f) {
		f.Add(seed)
	}
	f.Add(hugeStringLen)
	f.Add(hugeMsgLen)
	f.Add(wrap(0x0a, hugeStringLen))
	f.Add(wrap(0x12, hugeStringLen))

	f.Fuzz(func(_ *testing.T, input []byte) {
		for _, decode := range decoders {
			_ = decode(input)
		}
	})
}
