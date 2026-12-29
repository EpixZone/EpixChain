package evmd

import (
	"fmt"

	ibcexported "github.com/cosmos/ibc-go/v11/modules/core/exported"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// legacyNextSequenceSendPrefix is the prefix under which EpixChain v0.5.1 to
// v0.5.5 kept the next send sequence of a channel, followed by the channel
// id.
//
// Those releases were built on a development snapshot of ibc-go (pseudo
// version v10.0.0-beta.0.0.20251216200936-98a683ee20a3) whose channel keeper
// read and wrote the counter under "nextSequenceSend//{channel}". Every ibc-go
// release, before and after, keeps it under
// "nextSequenceSend/ports/{port}/channels/{channel}". The two switches are why
// the counter of channel-0 went back twice on mainnet:
//
//   - v0.5.1 (height 1,550,000) started reading the snapshot's key and found
//     nothing; the v0.5.2 handler (height 1,580,200) then set it to 1 while
//     the counterparty had seen 77 packets.
//   - v0.7.0 (height 3,861,000) went back to the release key, which still held
//     78 while the counterparty had seen 404 packets.
//
// The keys were never removed, and they still do two things:
//
//   - A channel opened between those two heights has its counter under the
//     snapshot's key only, so every send on it fails with "sequence send not
//     found".
//   - They sort before the release keys and ibc-go stops listing send
//     sequences at the first key it cannot parse, so a genesis export carries
//     no send sequence at all: a chain started from that export would number
//     the packets of every channel from a missing counter.
const legacyNextSequenceSendPrefix = "nextSequenceSend//"

// restoreIBCSendSequences gives a send sequence back to every channel that
// has none under the key ibc-go reads, taking the value from the key that
// EpixChain v0.5.1 to v0.5.5 wrote, and then removes those old keys (see
// legacyNextSequenceSendPrefix). It returns the number of channels restored
// and the number of old keys removed.
//
// The value under the old key is the right one: it counts the packets the
// channel sent before v0.7.0, and the channel could not send after that. On
// mainnet this restores channel-1 (to 5) and channel-2 (to 2), both to
// Osmosis.
//
// A channel that already has a send sequence keeps it, whatever the old key
// holds: channel-0 moved on from the old key's 405 long ago. A channel with
// no value under either key is left alone and reported in the log, because
// nothing tells how many packets it sent.
func (app *EVMD) restoreIBCSendSequences(ctx sdk.Context) (restored, removed int) {
	store := ctx.KVStore(app.GetKey(ibcexported.StoreKey))
	channelKeeper := app.IBCKeeper.ChannelKeeper

	// Read the old keys first and write afterwards: the store must not change
	// under an open iterator.
	var legacyKeys [][]byte
	legacySequences := make(map[string]uint64)
	prefix := []byte(legacyNextSequenceSendPrefix)
	iterator := storetypes.KVStorePrefixIterator(store, prefix)
	for ; iterator.Valid(); iterator.Next() {
		key := append([]byte(nil), iterator.Key()...)
		legacyKeys = append(legacyKeys, key)
		if value := iterator.Value(); len(value) == 8 {
			legacySequences[string(key[len(prefix):])] = sdk.BigEndianToUint64(value)
		}
	}
	iterator.Close()

	for _, channel := range channelKeeper.GetAllChannels(ctx) {
		if _, found := channelKeeper.GetNextSequenceSend(ctx, channel.PortId, channel.ChannelId); found {
			continue
		}

		sequence, ok := legacySequences[channel.ChannelId]
		if !ok {
			ctx.Logger().Error(
				"IBC channel has no send sequence and none to restore it from",
				"port", channel.PortId, "channel", channel.ChannelId,
			)
			continue
		}

		channelKeeper.SetNextSequenceSend(ctx, channel.PortId, channel.ChannelId, sequence)
		ctx.Logger().Info(
			"restored the send sequence of an IBC channel",
			"port", channel.PortId, "channel", channel.ChannelId, "next_sequence_send", sequence,
		)
		restored++
	}

	for _, key := range legacyKeys {
		store.Delete(key)
	}

	return restored, len(legacyKeys)
}

// logIBCSequences writes the sequence counters of every IBC channel to the
// log, so that an operator can compare them with the values from before the
// upgrade, and reports a channel whose send sequence is not above the highest
// packet it still has a commitment for. That cannot happen unless the counter
// went back.
func (app *EVMD) logIBCSequences(ctx sdk.Context) {
	channelKeeper := app.IBCKeeper.ChannelKeeper

	highestCommitment := make(map[string]uint64)
	for _, packet := range channelKeeper.GetAllPacketCommitments(ctx) {
		id := packet.PortId + "/" + packet.ChannelId
		if packet.Sequence > highestCommitment[id] {
			highestCommitment[id] = packet.Sequence
		}
	}

	for _, channel := range channelKeeper.GetAllChannels(ctx) {
		send, sendFound := channelKeeper.GetNextSequenceSend(ctx, channel.PortId, channel.ChannelId)
		recv, _ := channelKeeper.GetNextSequenceRecv(ctx, channel.PortId, channel.ChannelId)
		ack, _ := channelKeeper.GetNextSequenceAck(ctx, channel.PortId, channel.ChannelId)
		highest := highestCommitment[channel.PortId+"/"+channel.ChannelId]

		ctx.Logger().Info(
			"IBC channel after the upgrade",
			"port", channel.PortId, "channel", channel.ChannelId, "state", channel.State.String(),
			"next_sequence_send", send, "next_sequence_recv", recv, "next_sequence_ack", ack,
			"highest_pending_commitment", highest,
		)

		if !sendFound || send <= highest {
			ctx.Logger().Error(
				"IBC channel send sequence is missing or behind a packet it already sent",
				"port", channel.PortId, "channel", channel.ChannelId,
				"detail", fmt.Sprintf("next_sequence_send=%d found=%t highest_pending_commitment=%d", send, sendFound, highest),
			)
		}
	}
}
