package integration

import (
	"encoding/hex"
	"strings"
	"testing"

	abcitypes "github.com/cometbft/cometbft/abci/types"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"

	evm "github.com/cosmos/evm"
	"github.com/cosmos/evm/evmd"
	xidprecompile "github.com/cosmos/evm/precompiles/xid"
	testapp "github.com/cosmos/evm/testutil/app"
	"github.com/cosmos/evm/testutil/integration/evm/factory"
	"github.com/cosmos/evm/testutil/integration/evm/grpc"
	"github.com/cosmos/evm/testutil/integration/evm/network"
	"github.com/cosmos/evm/testutil/keyring"
	testutiltypes "github.com/cosmos/evm/testutil/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	xidtypes "github.com/cosmos/evm/x/xid/types"

	"github.com/cosmos/cosmos-sdk/baseapp"
)

// xidTestNetwork is a one-node network with the xID precompile active, the
// default .epix TLD and two funded accounts, each with enough for the
// registration fee of a name.
type xidTestNetwork struct {
	t       *testing.T
	app     *evmd.EVMD
	network *network.UnitTestNetwork
	factory factory.TxFactory
	keyring keyring.Keyring
	xidAddr common.Address
}

func newXIDTestNetwork(t *testing.T) *xidTestNetwork {
	t.Helper()
	var evmdApp *evmd.EVMD
	create := func(chainID string, evmChainID uint64, baseAppOptions ...func(*baseapp.BaseApp)) evm.EvmApp {
		createdApp := CreateEvmd(chainID, evmChainID, baseAppOptions...)
		evmdApp = createdApp.(*evmd.EVMD)
		return testapp.NewEvmAppAdapter(createdApp)
	}

	testKeyring := keyring.New(2)
	unitNetwork := network.NewUnitTestNetwork(create, network.WithPreFundedAccounts(testKeyring.GetAllAccAddrs()...))
	require.NotNil(t, evmdApp)

	return &xidTestNetwork{
		t:       t,
		app:     evmdApp,
		network: unitNetwork,
		factory: factory.New(unitNetwork, grpc.NewIntegrationHandler(unitNetwork)),
		keyring: testKeyring,
		xidAddr: common.HexToAddress(evmtypes.XIDPrecompileAddress),
	}
}

// send runs an EVM tx of the given account in its own block and requires it
// to succeed.
func (n *xidTestNetwork) send(account int, txArgs evmtypes.EvmTxArgs) abcitypes.ExecTxResult {
	n.t.Helper()
	txArgs.GasLimit = 2_000_000
	res, err := n.factory.ExecuteEthTx(n.keyring.GetPrivKey(account), txArgs)
	require.NoError(n.t, err)
	require.True(n.t, res.IsOK(), res.Log)
	require.NoError(n.t, n.network.NextBlock())
	return res
}

// callXID calls a write method of the xID precompile.
func (n *xidTestNetwork) callXID(account int, method string, args ...interface{}) abcitypes.ExecTxResult {
	n.t.Helper()
	input, err := factory.GenerateContractCallArgs(testutiltypes.CallArgs{ContractABI: xidprecompile.ABI, MethodName: method, Args: args})
	require.NoError(n.t, err)
	return n.send(account, evmtypes.EvmTxArgs{To: &n.xidAddr, Input: input})
}

// xidEvents returns the xID events of a tx result, each as its type and
// attributes. The digest update every write emits is left out.
func xidEvents(res abcitypes.ExecTxResult) []map[string]string {
	var out []map[string]string
	for _, ev := range res.Events {
		if !strings.HasPrefix(ev.Type, "xid_") || ev.Type == "xid_state_digest_updated" {
			continue
		}
		attrs := map[string]string{"type": ev.Type}
		for _, attr := range ev.Attributes {
			// baseapp adds the index of the message to every event
			if attr.Key != "msg_index" {
				attrs[attr.Key] = attr.Value
			}
		}
		out = append(out, attrs)
	}
	return out
}

// primaryNameSetLogs returns the PrimaryNameSet logs of a tx result, each as
// (owner, name, tld).
func (n *xidTestNetwork) primaryNameSetLogs(res abcitypes.ExecTxResult) [][3]string {
	n.t.Helper()
	ethRes, err := evmtypes.DecodeTxResponse(res.Data)
	require.NoError(n.t, err)
	event := xidprecompile.ABI.Events[xidprecompile.EventPrimaryNameSet]
	var out [][3]string
	for _, log := range ethRes.Logs {
		if log.Topics[0] != event.ID.Hex() {
			continue
		}
		vals, err := event.Inputs.NonIndexed().Unpack(log.Data)
		require.NoError(n.t, err)
		out = append(out, [3]string{common.HexToAddress(log.Topics[1]).Hex(), vals[0].(string), vals[1].(string)})
	}
	return out
}

// A write through the xID precompile, sent as a real EVM transaction, has the
// Cosmos events of the matching Msg in its result, and register and
// transferName log the primary name changes they make.
func TestXIDPrecompileTxEventsAndPrimaryNameLogs(t *testing.T) {
	n := newXIDTestNetwork(t)
	alice, bob := n.keyring.GetAddr(0), n.keyring.GetAddr(1)
	aliceAcc, bobAcc := n.keyring.GetAccAddr(0).String(), n.keyring.GetAccAddr(1).String()
	commitment := strings.Repeat("0", 63) + "7"

	// Registration takes two blocks: the commitment, then the reveal.
	var secret [32]byte
	copy(secret[:], strings.Repeat("s", 32))
	var commitment32 [32]byte
	copy(commitment32[:], xidtypes.ComputeNameCommitment("alice", "epix", alice.Bytes(), secret[:]))
	res := n.callXID(0, xidprecompile.CommitNameMethod, commitment32)
	require.Equal(t, []map[string]string{
		{"type": "xid_name_committed", "owner": aliceAcc, "commitment": hex.EncodeToString(commitment32[:])},
	}, xidEvents(res))

	res = n.callXID(0, xidprecompile.RegisterMethod, "alice", "epix", secret)
	events := xidEvents(res)
	require.Len(t, events, 2)
	require.Equal(t, "xid_name_registered", events[0]["type"])
	require.Equal(t, map[string]string{"type": "xid_primary_name_set", "name": "alice", "tld": "epix", "owner": aliceAcc}, events[1])
	require.Equal(t, [][3]string{{alice.Hex(), "alice", "epix"}}, n.primaryNameSetLogs(res))

	res = n.callXID(0, xidprecompile.SetDNSRecordMethod, "alice", "epix", uint16(xidtypes.DNSRecordTypeTXT), "hello", uint32(300))
	require.Equal(t, []map[string]string{
		{"type": "xid_dns_record_set", "name": "alice.epix", "value": "hello", "record_type": "16", "ttl": "300"},
	}, xidEvents(res))

	// The identity signs the link statement with the network's chain ID.
	device := xidtestutil.NewTestIdentity("integration-device")
	proof := device.LinkProof(n.network.GetChainID(), "alice", "epix", aliceAcc)
	res = n.callXID(0, xidprecompile.LinkIdentityMethod, "alice", "epix", device.Address, "phone", commitment, proof)
	events = xidEvents(res)
	require.Len(t, events, 3)
	require.Equal(t, map[string]string{
		"type": "xid_rln_commitment_set", "name": "alice.epix", "address": device.Address, "commitment": commitment, "previous_commitment": "",
	}, events[0])
	require.Equal(t, map[string]string{
		"type": "xid_identity_linked", "name": "alice.epix", "address": device.Address, "label": "phone", "rln_commitment": commitment,
	}, events[1])
	require.Equal(t, "xid_content_root_updated", events[2]["type"])

	res = n.callXID(0, xidprecompile.TransferNameMethod, "alice", "epix", bob)
	var types []string
	for _, ev := range xidEvents(res) {
		types = append(types, ev["type"])
	}
	require.Equal(t, []string{
		"xid_rln_commitment_set",
		"xid_name_transferred",
		"xid_identity_unlinked",
		"xid_content_root_updated",
		"xid_primary_name_set",
		"xid_primary_name_set",
	}, types)
	events = xidEvents(res)
	require.Equal(t, map[string]string{"type": "xid_primary_name_set", "name": "", "tld": "", "owner": aliceAcc}, events[4])
	require.Equal(t, map[string]string{"type": "xid_primary_name_set", "name": "alice", "tld": "epix", "owner": bobAcc}, events[5])
	require.Equal(t, [][3]string{
		{alice.Hex(), "", ""},
		{bob.Hex(), "alice", "epix"},
	}, n.primaryNameSetLogs(res))
}

// A contract calls another one that makes a DELEGATECALL to the xID
// precompile with empty calldata. The inner call has to fail like any other
// sub-call, so the outer transaction goes on and succeeds. It used to fail
// the whole transaction with a panic.
func TestDelegateCallToXIDPrecompileDoesNotFailTheTx(t *testing.T) {
	n := newXIDTestNetwork(t)

	// deploy returns the address of a contract whose code is runtime. The
	// init code is PUSH1 len, DUP1, PUSH1 9, PUSH0, CODECOPY, PUSH0, RETURN.
	deploy := func(runtime string) common.Address {
		code, err := hex.DecodeString(runtime)
		require.NoError(t, err)
		initCode := append([]byte{0x60, byte(len(code)), 0x80, 0x60, 0x09, 0x5f, 0x39, 0x5f, 0xf3}, code...)
		from := n.keyring.GetAddr(0)
		nonce := n.app.EVMKeeper.GetNonce(n.network.GetContext(), from)
		n.send(0, evmtypes.EvmTxArgs{Input: initCode})
		addr := crypto.CreateAddress(from, nonce)
		require.Equal(t, code, n.app.EVMKeeper.GetCode(n.network.GetContext(), n.app.EVMKeeper.GetCodeHash(n.network.GetContext(), addr)))
		return addr
	}
	// DELEGATECALL(gas 50000, to 0x...0900, no calldata), POP, STOP
	evil := deploy("5f5f60005f61090061c350f45000")
	// REVERT
	reverter := deploy("5f5ffd")
	// CALL(gas 100000, to the address in calldata), POP, slot0 += 1, STOP
	victim := deploy("5f5f5f5f5f5f35620186a0f1505f546001015f5500")

	counter := func() uint64 {
		return n.app.EVMKeeper.GetState(n.network.GetContext(), victim, common.Hash{}).Big().Uint64()
	}

	// control: a sub-call that reverts does not stop the caller
	n.send(0, evmtypes.EvmTxArgs{To: &victim, Input: common.LeftPadBytes(reverter.Bytes(), 32)})
	require.EqualValues(t, 1, counter())

	n.send(0, evmtypes.EvmTxArgs{To: &victim, Input: common.LeftPadBytes(evil.Bytes(), 32)})
	require.EqualValues(t, 2, counter())
}
