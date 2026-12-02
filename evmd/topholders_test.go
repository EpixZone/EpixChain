package evmd

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	abci "github.com/cometbft/cometbft/abci/types"
	cmttypes "github.com/cometbft/cometbft/types"

	dbm "github.com/cosmos/cosmos-db"
	srvflags "github.com/cosmos/evm/server/flags"
	testconstants "github.com/cosmos/evm/testutil/constants"
	"github.com/cosmos/evm/testutil/integration/evm/network"
	topholderstypes "github.com/cosmos/evm/x/topholders/types"
	vmtypes "github.com/cosmos/evm/x/vm/types"

	"cosmossdk.io/log/v2"
	"cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/codec"
	"github.com/cosmos/cosmos-sdk/crypto/keys/secp256k1"
	"github.com/cosmos/cosmos-sdk/server/api"
	serverconfig "github.com/cosmos/cosmos-sdk/server/config"
	servergrpc "github.com/cosmos/cosmos-sdk/server/grpc"
	"github.com/cosmos/cosmos-sdk/testutil/mock"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
)

// TestTopHoldersStaysOutOfConsensus guards against a node that sets
// topholders.enable computing a different app hash from one that does not.
// When topholders was an SDK module, every governance upgrade's RunMigrations
// returned an extra "topholders" entry on the enabled nodes only, which
// x/upgrade then wrote into its store at the upgrade height.
func TestTopHoldersStaysOutOfConsensus(t *testing.T) {
	newApp := func(enabled bool) *EVMD {
		opts := simtestutil.AppOptionsMap{
			flags.FlagHome:      t.TempDir(),
			srvflags.EVMChainID: testconstants.ExampleChainID.EVMChainID,
			"topholders.enable": enabled,
		}
		app := NewExampleApp(log.NewNopLogger(), dbm.NewMemDB(), true, opts,
			baseapp.SetChainID(testconstants.ExampleChainID.ChainID))
		t.Cleanup(func() { require.NoError(t, app.Close()) })
		return app
	}
	off, on := newApp(false), newApp(true)

	require.NotContains(t, on.ModuleManager.Modules, topholderstypes.ModuleName)
	require.Equal(t, off.ModuleManager.OrderPreBlockers, on.ModuleManager.OrderPreBlockers)
	require.Equal(t, off.ModuleManager.OrderBeginBlockers, on.ModuleManager.OrderBeginBlockers)
	require.Equal(t, off.ModuleManager.OrderEndBlockers, on.ModuleManager.OrderEndBlockers)
	require.Equal(t, off.ModuleManager.OrderInitGenesis, on.ModuleManager.OrderInitGenesis)

	// The upgrade path that diverged on mainnet: RunMigrations from a stored
	// version map that has never contained topholders must return the same
	// map whether or not the node enables it.
	runMigrations := func(app *EVMD) module.VersionMap {
		ctx := app.NewContext(true)
		fromVM := off.ModuleManager.GetVersionMap()
		vm, err := app.ModuleManager.RunMigrations(ctx, app.Configurator(), fromVM)
		require.NoError(t, err)
		return vm
	}
	require.Equal(t, runMigrations(off), runMigrations(on))

	// The query service is still served on the nodes that enable it.
	const route = "/topholders.v1.Query/TopHolders"
	require.NotNil(t, on.GRPCQueryRouter().Route(route))
	require.Nil(t, off.GRPCQueryRouter().Route(route))
}

// TestTopHoldersServedFromCommittedState checks the API end to end on a node
// that enables topholders: after a block is committed, the background
// refresher fills the cache from committed state, both query methods answer
// through ABCI Query, and the REST routes answer through the app's gRPC
// server and gateway, wired the way `epixd start` wires them.
func TestTopHoldersServedFromCommittedState(t *testing.T) {
	chainID := testconstants.ExampleChainID.ChainID
	evmChainID := testconstants.ExampleChainID.EVMChainID

	app := NewExampleApp(log.NewNopLogger(), dbm.NewMemDB(), true, simtestutil.AppOptionsMap{
		flags.FlagHome:      t.TempDir(),
		srvflags.EVMChainID: evmChainID,
		"topholders.enable": true,
	}, baseapp.SetChainID(chainID))
	t.Cleanup(func() { require.NoError(t, app.Close()) })

	// One validator, bonded by the first genesis account (the delegator).
	privVal := mock.NewPV()
	pubKey, err := privVal.GetPubKey()
	require.NoError(t, err)
	valSet := cmttypes.NewValidatorSet([]*cmttypes.Validator{cmttypes.NewValidator(pubKey, 1)})
	delegator := authtypes.NewBaseAccount(secp256k1.GenPrivKey().PubKey().Address().Bytes(), nil, 0, 0)
	balance := banktypes.Balance{
		Address: delegator.GetAddress().String(),
		Coins:   sdk.NewCoins(sdk.NewCoin(vmtypes.DefaultEVMExtendedDenom, math.NewInt(100000000000000))),
	}

	genesisState, err := simtestutil.GenesisStateWithValSet(app.AppCodec(), app.DefaultGenesis(), valSet,
		[]authtypes.GenesisAccount{delegator}, balance)
	require.NoError(t, err)
	var bankGenesis banktypes.GenesisState
	app.AppCodec().MustUnmarshalJSON(genesisState[banktypes.ModuleName], &bankGenesis)
	bankGenesis.DenomMetadata = network.GenerateBankGenesisMetadata(evmChainID)
	genesisState[banktypes.ModuleName] = app.AppCodec().MustMarshalJSON(&bankGenesis)
	var evmGenesis vmtypes.GenesisState
	app.AppCodec().MustUnmarshalJSON(genesisState[vmtypes.ModuleName], &evmGenesis)
	evmGenesis.Params.EvmDenom = testconstants.ChainsCoinInfo[evmChainID].Denom
	genesisState[vmtypes.ModuleName] = app.AppCodec().MustMarshalJSON(&evmGenesis)
	stateBytes, err := json.Marshal(genesisState)
	require.NoError(t, err)

	_, err = app.InitChain(&abci.RequestInitChain{
		ConsensusParams: simtestutil.DefaultConsensusParams,
		AppStateBytes:   stateBytes,
		ChainId:         chainID,
	})
	require.NoError(t, err)

	query := func(path string, req interface{ Marshal() ([]byte, error) }) *abci.ResponseQuery {
		bz, err := req.Marshal()
		require.NoError(t, err)
		resp, err := app.Query(context.Background(), &abci.RequestQuery{Path: path, Data: bz})
		require.NoError(t, err)
		return resp
	}
	const topHoldersPath = "/topholders.v1.Query/TopHolders"
	const cacheStatusPath = "/topholders.v1.Query/CacheStatus"

	blockTime := time.Now().UTC().Truncate(time.Second)
	_, err = app.FinalizeBlock(&abci.RequestFinalizeBlock{Height: 1, Time: blockTime})
	require.NoError(t, err)
	_, err = app.Commit()
	require.NoError(t, err)

	// The refresher retries every 10s until committed state is queryable.
	var topResp topholderstypes.QueryTopHoldersResponse
	require.Eventually(t, func() bool {
		resp := query(topHoldersPath, &topholderstypes.QueryTopHoldersRequest{})
		if resp.Code != 0 {
			return false
		}
		require.NoError(t, topResp.Unmarshal(resp.Value))
		return len(topResp.Holders) > 0
	}, 30*time.Second, 100*time.Millisecond, "top holders cache was never filled from committed state")

	require.Equal(t, int64(1), topResp.BlockHeight)
	require.Equal(t, blockTime.Unix(), topResp.LastUpdated)
	var found *topholderstypes.HolderInfo
	for i := range topResp.Holders {
		if topResp.Holders[i].Address == delegator.GetAddress().String() {
			found = &topResp.Holders[i]
		}
	}
	require.NotNil(t, found, "the genesis delegator should be listed")
	require.True(t, found.BondedBalance.IsPositive(), "its delegation should count as bonded balance")
	require.Equal(t, uint32(1), topResp.Holders[0].Rank)

	resp := query(cacheStatusPath, &topholderstypes.QueryCacheStatusRequest{})
	require.Equal(t, uint32(0), resp.Code)
	var status topholderstypes.QueryCacheStatusResponse
	require.NoError(t, status.Unmarshal(resp.Value))
	require.Equal(t, int64(1), status.BlockHeight)
	require.EqualValues(t, len(topResp.Holders), status.TotalHolders)

	// REST: gateway -> gRPC client -> the app's gRPC server, as in epixd start.
	clientCtx := client.Context{}.
		WithInterfaceRegistry(app.InterfaceRegistry()).
		WithCodec(app.AppCodec()).
		WithTxConfig(app.GetTxConfig()).
		WithChainID(chainID)
	grpcSrv, err := servergrpc.NewGRPCServer(clientCtx, app, serverconfig.DefaultConfig().GRPC)
	require.NoError(t, err)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = grpcSrv.Serve(lis) }()
	t.Cleanup(grpcSrv.Stop)
	conn, err := grpc.NewClient(lis.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(codec.NewProtoCodec(clientCtx.InterfaceRegistry).GRPCCodec())),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	apiSvr := api.New(clientCtx.WithGRPCClient(conn), log.NewNopLogger(), grpcSrv)
	app.RegisterAPIRoutes(apiSvr, serverconfig.APIConfig{})

	getJSON := func(path string) map[string]any {
		rec := httptest.NewRecorder()
		apiSvr.GRPCGatewayRouter.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		body, err := io.ReadAll(rec.Body)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, rec.Code, "GET %s: %s", path, body)
		var out map[string]any
		require.NoError(t, json.Unmarshal(body, &out), string(body))
		return out
	}

	rest := getJSON("/topholders/v1/top_holders?pagination.limit=10")
	require.Equal(t, "1", rest["block_height"])
	holders, ok := rest["holders"].([]any)
	require.True(t, ok)
	require.Len(t, holders, len(topResp.Holders))
	var restAddrs []any
	for _, h := range holders {
		restAddrs = append(restAddrs, h.(map[string]any)["address"])
	}
	require.Contains(t, restAddrs, delegator.GetAddress().String())

	restStatus := getJSON("/topholders/v1/cache_status")
	require.Equal(t, "1", restStatus["block_height"])
	require.Equal(t, float64(len(topResp.Holders)), restStatus["total_holders"])
}
