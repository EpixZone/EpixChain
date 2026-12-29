package evmd

import (
	"crypto/sha256"
	"testing"

	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	transfertypes "github.com/cosmos/ibc-go/v11/modules/apps/transfer/types"
	clienttypes "github.com/cosmos/ibc-go/v11/modules/core/02-client/types"
	connectiontypes "github.com/cosmos/ibc-go/v11/modules/core/03-connection/types"
	channeltypes "github.com/cosmos/ibc-go/v11/modules/core/04-channel/types"
	ibcexported "github.com/cosmos/ibc-go/v11/modules/core/exported"
	ibctm "github.com/cosmos/ibc-go/v11/modules/light-clients/07-tendermint"

	testconstants "github.com/cosmos/evm/testutil/constants"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// The IBC keepers must keep their state under the keys mainnet has it under.
//
// Twice a dependency change moved the next send sequence of a channel to
// another key without a migration (EpixChain v0.5.1 and v0.7.0, see
// legacyNextSequenceSendKey), and each time the channel started numbering its
// packets from a stale counter. Both times the key functions in ibc-go's host
// package were unchanged: it was the keeper that used another one. So this
// test goes through the keepers, as the chain does, and reads the raw store
// at the literal keys. Every key below was read from the mainnet store with
// an ABCI query at height 7,208,000.
//
// If this test fails after a dependency bump, IBC state is about to be
// orphaned at the next upgrade: write a store migration before releasing.
func TestIBCStateStaysWhereMainnetKeepsIt(t *testing.T) {
	configurator := evmtypes.NewEVMConfigurator()
	configurator.ResetTestConfig()
	t.Cleanup(configurator.ResetTestConfig)

	chainID := testconstants.ExampleChainID
	app := Setup(t, chainID.ChainID, chainID.EVMChainID)
	ctx := app.NewContextLegacy(false, cmtproto.Header{Height: 2, ChainID: chainID.ChainID})

	ibcStore := ctx.KVStore(app.GetKey(ibcexported.StoreKey))
	transferStore := ctx.KVStore(app.GetKey(transfertypes.StoreKey))

	const (
		port     = "transfer"
		channel  = "channel-0"
		clientID = "07-tendermint-0"
	)
	hash := sha256.Sum256([]byte("payload"))

	channelKeeper := app.IBCKeeper.ChannelKeeper
	channelKeeper.SetChannel(ctx, port, channel, channeltypes.NewChannel(
		channeltypes.OPEN, channeltypes.UNORDERED,
		channeltypes.NewCounterparty(port, "channel-108456"), []string{"connection-1"}, "ics20-1",
	))
	channelKeeper.SetNextSequenceSend(ctx, port, channel, 1151)
	channelKeeper.SetNextSequenceRecv(ctx, port, channel, 7)
	channelKeeper.SetNextSequenceAck(ctx, port, channel, 9)
	channelKeeper.SetPacketCommitment(ctx, port, channel, 924, hash[:])
	channelKeeper.SetPacketReceipt(ctx, port, channel, 3)
	channelKeeper.SetPacketAcknowledgement(ctx, port, channel, 5, hash[:])
	channelKeeper.SetNextChannelSequence(ctx, 3)

	app.IBCKeeper.ConnectionKeeper.SetConnection(ctx, "connection-1", connectiontypes.ConnectionEnd{ClientId: clientID})
	app.IBCKeeper.ConnectionKeeper.SetNextConnectionSequence(ctx, 4)

	app.IBCKeeper.ClientKeeper.SetClientState(ctx, clientID, &ibctm.ClientState{ChainId: "osmosis-1"})
	app.IBCKeeper.ClientKeeper.SetClientConsensusState(
		ctx, clientID, clienttypes.NewHeight(1, 79454631), &ibctm.ConsensusState{NextValidatorsHash: hash[:]},
	)
	app.IBCKeeper.ClientKeeper.SetNextClientSequence(ctx, 5)

	uosmo := transfertypes.NewDenom("uosmo", transfertypes.NewHop(port, channel))
	app.TransferKeeper.SetDenom(ctx, uosmo)
	app.TransferKeeper.SetTotalEscrowForDenom(ctx, sdk.NewCoin("aepix", math.NewInt(42)))
	app.TransferKeeper.SetPort(ctx, port)

	uint64Value := func(v uint64) []byte { return sdk.Uint64ToBigEndian(v) }

	// The ibc store. A nil want only requires the key to be there.
	for _, tc := range []struct {
		key  string
		want []byte
	}{
		{"nextSequenceSend/ports/transfer/channels/channel-0", uint64Value(1151)},
		{"nextSequenceRecv/ports/transfer/channels/channel-0", uint64Value(7)},
		{"nextSequenceAck/ports/transfer/channels/channel-0", uint64Value(9)},
		{"commitments/ports/transfer/channels/channel-0/sequences/924", hash[:]},
		{"receipts/ports/transfer/channels/channel-0/sequences/3", nil},
		{"acks/ports/transfer/channels/channel-0/sequences/5", hash[:]},
		{"channelEnds/ports/transfer/channels/channel-0", nil},
		{"connections/connection-1", nil},
		{"clients/07-tendermint-0/clientState", nil},
		{"clients/07-tendermint-0/consensusStates/1-79454631", nil},
		{"nextChannelSequence", uint64Value(3)},
		{"nextConnectionSequence", uint64Value(4)},
		{"nextClientSequence", uint64Value(5)},
	} {
		got := ibcStore.Get([]byte(tc.key))
		require.NotEmpty(t, got, "ibc store has nothing under %q", tc.key)
		if tc.want != nil {
			require.Equal(t, tc.want, got, tc.key)
		}
	}

	// The transfer store. A denom is kept under 0x03 followed by the SHA-256
	// of its full path, the same hash its ibc/... voucher name carries.
	denomHash := sha256.Sum256([]byte("transfer/channel-0/uosmo"))
	require.Equal(t, "ibc/ED07A3391A112B175915CD8FAF43A2DA8E4790EDE12566649D0C2F97716B8518", uosmo.IBCDenom())
	require.NotEmpty(t, transferStore.Get(append([]byte{0x03}, denomHash[:]...)), "transfer store: denom")
	require.NotEmpty(t, transferStore.Get([]byte("totalEscrowForDenom/aepix")), "transfer store: total escrow")
	require.Equal(t, []byte(port), transferStore.Get([]byte{0x01}), "transfer store: port")
	require.NotEmpty(t, transferStore.Get([]byte("params")), "transfer store: params")
}
