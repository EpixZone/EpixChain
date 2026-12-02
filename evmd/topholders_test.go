package evmd

import (
	"testing"

	"github.com/stretchr/testify/require"

	dbm "github.com/cosmos/cosmos-db"
	srvflags "github.com/cosmos/evm/server/flags"
	testconstants "github.com/cosmos/evm/testutil/constants"
	topholderstypes "github.com/cosmos/evm/x/topholders/types"

	"cosmossdk.io/log/v2"

	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client/flags"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	"github.com/cosmos/cosmos-sdk/types/module"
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
