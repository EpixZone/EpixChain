package evmd

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	testconstants "github.com/cosmos/evm/testutil/constants"
	erc20types "github.com/cosmos/evm/x/erc20/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	ibctransfertypes "github.com/cosmos/ibc-go/v11/modules/apps/transfer/types"
	channeltypes "github.com/cosmos/ibc-go/v11/modules/core/04-channel/types"
	ibcexported "github.com/cosmos/ibc-go/v11/modules/core/exported"

	"cosmossdk.io/core/header"
	"cosmossdk.io/math"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/cosmos/cosmos-sdk/x/feegrant"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	upgradetypes "github.com/cosmos/cosmos-sdk/x/upgrade/types"
)

// setupV080Upgrade returns an app and a context at the upgrade height.
func setupV080Upgrade(t *testing.T) (*EVMD, sdk.Context) {
	t.Helper()

	// InitChain sets the EVM test config once per process, and other tests in
	// this package run InitChain too. Reset it before and after, so this test
	// works wherever it lands in the run order.
	configurator := evmtypes.NewEVMConfigurator()
	configurator.ResetTestConfig()
	t.Cleanup(configurator.ResetTestConfig)

	chainID := testconstants.ExampleChainID
	app := Setup(t, chainID.ChainID, chainID.EVMChainID)

	const upgradeHeight = 2
	ctx := app.NewContextLegacy(false, cmtproto.Header{Height: upgradeHeight, ChainID: chainID.ChainID}).
		WithHeaderInfo(header.Info{Height: upgradeHeight, ChainID: chainID.ChainID})

	return app, ctx
}

// The v0.8.0 upgrade runs the three module migrations a chain on EpixChain
// v0.7.6 (Cosmos SDK v0.54.3) has pending, leaves nothing pending, and sets the
// staking key rotation fee to 1 EPIX in the bond denom.
func TestUpgradeV080RunsTheSDKMigrationsAndSetsTheKeyRotationFee(t *testing.T) {
	app, ctx := setupV080Upgrade(t)

	require.True(t, app.UpgradeKeeper.HasHandler(UpgradeName_v0_8_0))

	// The module versions mainnet stores under v0.7.6.
	versions, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	versions[authtypes.ModuleName] = 6
	versions[stakingtypes.ModuleName] = 5
	versions[feegrant.ModuleName] = 2
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, versions))

	plan := upgradetypes.Plan{Name: UpgradeName_v0_8_0, Height: ctx.BlockHeight()}
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, plan))

	versionsAfter, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, app.ModuleManager.GetVersionMap(), versionsAfter)
	require.EqualValues(t, 7, versionsAfter[authtypes.ModuleName])
	require.EqualValues(t, 6, versionsAfter[stakingtypes.ModuleName])
	require.EqualValues(t, 3, versionsAfter[feegrant.ModuleName])

	stakingParams, err := app.StakingKeeper.GetParams(ctx)
	require.NoError(t, err)
	oneEpix := math.NewIntWithDecimal(1, 18)
	require.Equal(t, sdk.NewCoin(stakingParams.BondDenom, oneEpix), stakingParams.KeyRotationFee)
	require.NoError(t, stakingParams.Validate())

	doneHeight, err := app.UpgradeKeeper.GetDoneHeight(ctx, UpgradeName_v0_8_0)
	require.NoError(t, err)
	require.EqualValues(t, ctx.BlockHeight(), doneHeight)
}

// EpixChain v0.5.1 to v0.5.5 kept the next send sequence of a channel under
// "nextSequenceSend//{channel}", every other release keeps it under
// "nextSequenceSend/ports/{port}/channels/{channel}". The v0.8.0 upgrade gives
// a channel that only has the old key its send sequence back and touches
// nothing else. The three channels mirror mainnet's.
func TestUpgradeV080RestoresIBCSendSequences(t *testing.T) {
	app, ctx := setupV080Upgrade(t)

	store := ctx.KVStore(app.GetKey(ibcexported.StoreKey))
	channelKeeper := app.IBCKeeper.ChannelKeeper

	openChannel := func(channelID, counterpartyChannelID, connectionID string) {
		channelKeeper.SetChannel(ctx, "transfer", channelID, channeltypes.NewChannel(
			channeltypes.OPEN, channeltypes.UNORDERED,
			channeltypes.NewCounterparty("transfer", counterpartyChannelID),
			[]string{connectionID}, "ics20-1",
		))
		channelKeeper.SetNextSequenceRecv(ctx, "transfer", channelID, 1)
		channelKeeper.SetNextSequenceAck(ctx, "transfer", channelID, 1)
	}

	// channel-0: live counter under the release key, a stale one under the
	// old key.
	openChannel("channel-0", "channel-108456", "connection-1")
	channelKeeper.SetNextSequenceSend(ctx, "transfer", "channel-0", 1151)
	store.Set([]byte("nextSequenceSend//channel-0"), sdk.Uint64ToBigEndian(405))

	// channel-1: opened under v0.5.x, sent four packets, counter under the
	// old key only.
	openChannel("channel-1", "channel-108601", "connection-2")
	store.Set([]byte("nextSequenceSend//channel-1"), sdk.Uint64ToBigEndian(5))

	// channel-2: as channel-1, one packet sent.
	openChannel("channel-2", "channel-109008", "connection-3")
	store.Set([]byte("nextSequenceSend//channel-2"), sdk.Uint64ToBigEndian(2))

	// channel-3: no counter anywhere. Nothing tells how many packets it
	// sent, so the upgrade must not invent a value.
	openChannel("channel-3", "channel-1", "connection-4")

	_, found := channelKeeper.GetNextSequenceSend(ctx, "transfer", "channel-1")
	require.False(t, found, "channel-1 must start without a send sequence")

	plan := upgradetypes.Plan{Name: UpgradeName_v0_8_0, Height: ctx.BlockHeight()}
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, plan))

	for channelID, want := range map[string]uint64{"channel-0": 1151, "channel-1": 5, "channel-2": 2} {
		got, found := channelKeeper.GetNextSequenceSend(ctx, "transfer", channelID)
		require.True(t, found, channelID)
		require.Equal(t, want, got, channelID)

		// The counter is where ibc-go and relayers read it.
		raw := store.Get([]byte("nextSequenceSend/ports/transfer/channels/" + channelID))
		require.Equal(t, sdk.Uint64ToBigEndian(want), raw, channelID)
	}

	_, found = channelKeeper.GetNextSequenceSend(ctx, "transfer", "channel-3")
	require.False(t, found, "channel-3 has nothing to restore from")

	// The old keys are gone. ibc-go stops listing send sequences at the first
	// key it cannot parse and the old keys sorted first, so with them in the
	// store a genesis export carried no send sequence at all.
	for _, channelID := range []string{"channel-0", "channel-1", "channel-2"} {
		require.False(t, store.Has([]byte("nextSequenceSend//"+channelID)), channelID)
	}
	exported := make(map[string]uint64)
	for _, sequence := range channelKeeper.GetAllPacketSendSeqs(ctx) {
		exported[sequence.ChannelId] = sequence.Sequence
	}
	require.Equal(t, map[string]uint64{"channel-0": 1151, "channel-1": 5, "channel-2": 2}, exported)

	// Running it again changes nothing.
	restored, removed := app.restoreIBCSendSequences(ctx)
	require.Zero(t, restored)
	require.Zero(t, removed)
}

// The staking module burns the key rotation fee from a module account that
// it creates on first use, and it refuses to if another kind of account is at
// that address. The upgrade creates the account.
func TestUpgradeV080CreatesTheKeyRotationFeePool(t *testing.T) {
	app, ctx := setupV080Upgrade(t)

	addr := removeKeyRotationFeePool(t, app, ctx)
	require.Nil(t, app.AccountKeeper.GetAccount(ctx, addr))

	plan := upgradetypes.Plan{Name: UpgradeName_v0_8_0, Height: ctx.BlockHeight()}
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, plan))

	requireKeyRotationFeePool(t, app, ctx)
}

// Until the upgrade the pool address is not blocked, so anyone can create a
// plain account there by sending it coins. The upgrade turns that account
// into the module account and keeps its number and balance, so that key
// rotation works.
func TestUpgradeV080TakesOverAnAccountAtTheKeyRotationFeePoolAddress(t *testing.T) {
	app, ctx := setupV080Upgrade(t)

	addr := removeKeyRotationFeePool(t, app, ctx)
	squatter := app.AccountKeeper.NewAccountWithAddress(ctx, addr)
	app.AccountKeeper.SetAccount(ctx, squatter)
	_, isModuleAccount := app.AccountKeeper.GetAccount(ctx, addr).(sdk.ModuleAccountI)
	require.False(t, isModuleAccount)

	// Dust sent to the address, as a plain bank send would on v0.7.6, where
	// the address is not blocked yet.
	stakingParams, err := app.StakingKeeper.GetParams(ctx)
	require.NoError(t, err)
	dust := sdk.NewCoins(sdk.NewInt64Coin(stakingParams.BondDenom, 7))
	sender := sdk.AccAddress("dust sender address.")
	require.NoError(t, app.BankKeeper.MintCoins(ctx, erc20types.ModuleName, dust))
	require.NoError(t, app.BankKeeper.SendCoinsFromModuleToAccount(ctx, erc20types.ModuleName, sender, dust))
	require.NoError(t, app.BankKeeper.SendCoins(ctx, sender, addr, dust))

	plan := upgradetypes.Plan{Name: UpgradeName_v0_8_0, Height: ctx.BlockHeight()}
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, plan))

	pool := requireKeyRotationFeePool(t, app, ctx)
	require.Equal(t, squatter.GetAccountNumber(), pool.GetAccountNumber())
	require.Equal(t, dust, app.BankKeeper.GetAllBalances(ctx, addr))
}

// removeKeyRotationFeePool removes the key rotation fee pool account, which a
// chain that starts on this release has from genesis and a chain on v0.7.6
// does not, and returns its address.
func removeKeyRotationFeePool(t *testing.T, app *EVMD, ctx sdk.Context) sdk.AccAddress {
	t.Helper()

	addr := authtypes.NewModuleAddress(stakingtypes.KeyRotationFeePoolName)
	if account := app.AccountKeeper.GetAccount(ctx, addr); account != nil {
		app.AccountKeeper.RemoveAccount(ctx, account)
	}
	return addr
}

// requireKeyRotationFeePool checks that the staking module finds its key
// rotation fee pool as a module account that may burn, and returns it.
func requireKeyRotationFeePool(t *testing.T, app *EVMD, ctx sdk.Context) sdk.ModuleAccountI {
	t.Helper()

	// The account has to be in state already. GetAccount only reads, where the
	// module account lookup below would create a missing account and hide an
	// upgrade that did not.
	stored := app.AccountKeeper.GetAccount(ctx, authtypes.NewModuleAddress(stakingtypes.KeyRotationFeePoolName))
	require.NotNil(t, stored, "the upgrade left no account at the key rotation fee pool address")
	storedModuleAccount, isModuleAccount := stored.(sdk.ModuleAccountI)
	require.True(t, isModuleAccount, "the account at the key rotation fee pool address is a %T", stored)
	require.Equal(t, []string{authtypes.Burner}, storedModuleAccount.GetPermissions())

	// This is the lookup the staking module does when a validator rotates its
	// key. It panics if the account at the address is not a module account.
	pool, permissions := app.AccountKeeper.GetModuleAccountAndPermissions(ctx, stakingtypes.KeyRotationFeePoolName)
	require.NotNil(t, pool)
	require.Equal(t, []string{authtypes.Burner}, permissions)
	require.Equal(t, stakingtypes.KeyRotationFeePoolName, pool.GetName())
	require.True(t, pool.HasPermission(authtypes.Burner))

	return pool
}

// A rehearsal on real state: load the complete ibc and transfer stores of
// mainnet, as dumped by an ABCI subspace query, into a fresh app, run the
// v0.8.0 upgrade and check what it changed. Mainnet's IBC state carries what
// a new test chain does not: the old send sequence keys, two channels with no
// send sequence, hundreds of packet commitments and expired clients.
//
// The dumps are not in the repository. Point EPIX_IBC_STORE_DUMP and
// EPIX_TRANSFER_STORE_DUMP at JSON files of the form {"hex key": "hex value"}
// to run it; without them the test is skipped.
func TestUpgradeV080OnMainnetIBCState(t *testing.T) {
	ibcDump, transferDump := os.Getenv("EPIX_IBC_STORE_DUMP"), os.Getenv("EPIX_TRANSFER_STORE_DUMP")
	if ibcDump == "" || transferDump == "" {
		t.Skip("EPIX_IBC_STORE_DUMP and EPIX_TRANSFER_STORE_DUMP are not set")
	}

	app, ctx := setupV080Upgrade(t)
	ibcStore := ctx.KVStore(app.GetKey(ibcexported.StoreKey))
	transferStore := ctx.KVStore(app.GetKey(ibctransfertypes.StoreKey))

	clearStore(ibcStore)
	clearStore(transferStore)
	ibcBefore := loadStoreDump(t, ibcStore, ibcDump)
	transferBefore := loadStoreDump(t, transferStore, transferDump)

	channelKeeper := app.IBCKeeper.ChannelKeeper
	channels := channelKeeper.GetAllChannels(ctx)
	require.NotEmpty(t, channels)

	// What every channel has before the upgrade, under either key.
	type counters struct {
		send, legacySend, recv, ack             uint64
		hasSend, hasLegacySend, hasRecv, hasAck bool
	}
	before := make(map[string]counters)
	for _, channel := range channels {
		var c counters
		c.send, c.hasSend = channelKeeper.GetNextSequenceSend(ctx, channel.PortId, channel.ChannelId)
		c.recv, c.hasRecv = channelKeeper.GetNextSequenceRecv(ctx, channel.PortId, channel.ChannelId)
		c.ack, c.hasAck = channelKeeper.GetNextSequenceAck(ctx, channel.PortId, channel.ChannelId)
		if bz := ibcStore.Get([]byte(legacyNextSequenceSendPrefix + channel.ChannelId)); len(bz) == 8 {
			c.legacySend, c.hasLegacySend = sdk.BigEndianToUint64(bz), true
		}
		before[channel.ChannelId] = c
		t.Logf("before: %s/%s send=%d (found %t) old key=%d (found %t) recv=%d ack=%d",
			channel.PortId, channel.ChannelId, c.send, c.hasSend, c.legacySend, c.hasLegacySend, c.recv, c.ack)
	}

	versions, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	versions[authtypes.ModuleName] = 6
	versions[stakingtypes.ModuleName] = 5
	versions[feegrant.ModuleName] = 2
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, versions))

	plan := upgradetypes.Plan{Name: UpgradeName_v0_8_0, Height: ctx.BlockHeight()}
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, plan))

	// Every channel has a send sequence: its own if it had one, else the one
	// under the old key. Receive and ack sequences are untouched.
	wantChanged := make(map[string][]byte) // key -> new value, nil for removed
	for _, channel := range channels {
		c := before[channel.ChannelId]
		require.True(t, c.hasSend || c.hasLegacySend, "%s has no send sequence under either key", channel.ChannelId)

		want := c.send
		if !c.hasSend {
			want = c.legacySend
			wantChanged["nextSequenceSend/ports/"+channel.PortId+"/channels/"+channel.ChannelId] = sdk.Uint64ToBigEndian(want)
		}
		if c.hasLegacySend {
			wantChanged[legacyNextSequenceSendPrefix+channel.ChannelId] = nil
		}

		send, found := channelKeeper.GetNextSequenceSend(ctx, channel.PortId, channel.ChannelId)
		require.True(t, found, channel.ChannelId)
		require.Equal(t, want, send, channel.ChannelId)

		recv, found := channelKeeper.GetNextSequenceRecv(ctx, channel.PortId, channel.ChannelId)
		require.Equal(t, c.hasRecv, found, channel.ChannelId)
		require.Equal(t, c.recv, recv, channel.ChannelId)
		ack, found := channelKeeper.GetNextSequenceAck(ctx, channel.PortId, channel.ChannelId)
		require.Equal(t, c.hasAck, found, channel.ChannelId)
		require.Equal(t, c.ack, ack, channel.ChannelId)
		t.Logf("after:  %s/%s send=%d recv=%d ack=%d", channel.PortId, channel.ChannelId, send, recv, ack)
	}

	// A genesis export lists the send sequence of every channel again.
	require.Len(t, channelKeeper.GetAllPacketSendSeqs(ctx), len(channels))

	// Nothing else in the two stores changed: not one client, connection,
	// channel, commitment, receipt, acknowledgement, denom or escrow total.
	ibcAfter := readStore(ibcStore)
	for key, value := range wantChanged {
		if value == nil {
			require.NotContains(t, ibcAfter, key)
			delete(ibcBefore, key)
			continue
		}
		require.Equal(t, value, ibcAfter[key], key)
		ibcBefore[key] = value
	}
	require.Equal(t, ibcBefore, ibcAfter)
	require.Equal(t, transferBefore, readStore(transferStore))
	t.Logf("ibc store: %d keys, %d changed by the upgrade; transfer store: %d keys, none changed",
		len(ibcAfter), len(wantChanged), len(transferBefore))
}

// clearStore removes every key of a store.
func clearStore(store storetypes.KVStore) {
	var keys [][]byte
	iterator := store.Iterator(nil, nil)
	for ; iterator.Valid(); iterator.Next() {
		keys = append(keys, append([]byte(nil), iterator.Key()...))
	}
	iterator.Close()
	for _, key := range keys {
		store.Delete(key)
	}
}

// readStore returns every key and value of a store.
func readStore(store storetypes.KVStore) map[string][]byte {
	pairs := make(map[string][]byte)
	iterator := store.Iterator(nil, nil)
	defer iterator.Close()
	for ; iterator.Valid(); iterator.Next() {
		pairs[string(iterator.Key())] = append([]byte(nil), iterator.Value()...)
	}
	return pairs
}

// loadStoreDump writes a {"hex key": "hex value"} JSON dump into a store and
// returns what it wrote.
func loadStoreDump(t *testing.T, store storetypes.KVStore, path string) map[string][]byte {
	t.Helper()

	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var dump map[string]string
	require.NoError(t, json.Unmarshal(raw, &dump))
	require.NotEmpty(t, dump)

	pairs := make(map[string][]byte, len(dump))
	for hexKey, hexValue := range dump {
		key, err := hex.DecodeString(hexKey)
		require.NoError(t, err)
		value, err := hex.DecodeString(hexValue)
		require.NoError(t, err)
		store.Set(key, value)
		pairs[string(key)] = value
	}
	return pairs
}
