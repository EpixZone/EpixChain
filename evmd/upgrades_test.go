package evmd

import (
	"testing"

	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	testconstants "github.com/cosmos/evm/testutil/constants"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	"cosmossdk.io/core/header"

	upgradetypes "github.com/cosmos/cosmos-sdk/x/upgrade/types"
)

// The v0.7.5 and v0.7.6 upgrades are coordination boundaries only: applying
// one must succeed and must not migrate any module, because neither release
// changes store keys, params or module consensus versions.
func TestUpgradeV075IsMigrationsOnlyBoundary(t *testing.T) {
	requireMigrationsOnlyBoundary(t, UpgradeName_v0_7_5)
}

func TestUpgradeV076IsMigrationsOnlyBoundary(t *testing.T) {
	requireMigrationsOnlyBoundary(t, UpgradeName_v0_7_6)
}

func requireMigrationsOnlyBoundary(t *testing.T, upgradeName string) {
	t.Helper()

	// InitChain sets the EVM test config once per process, and other tests in
	// this package run InitChain too. Reset it before and after, so this test
	// works wherever it lands in the run order.
	configurator := evmtypes.NewEVMConfigurator()
	configurator.ResetTestConfig()
	t.Cleanup(configurator.ResetTestConfig)

	chainID := testconstants.ExampleChainID
	app := Setup(t, chainID.ChainID, chainID.EVMChainID)

	require.True(t, app.UpgradeKeeper.HasHandler(upgradeName))

	const upgradeHeight = 2
	ctx := app.NewContextLegacy(false, cmtproto.Header{Height: upgradeHeight, ChainID: chainID.ChainID}).
		WithHeaderInfo(header.Info{Height: upgradeHeight, ChainID: chainID.ChainID})

	versionsBefore, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, versionsBefore)

	plan := upgradetypes.Plan{Name: upgradeName, Height: upgradeHeight}
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, plan))

	versionsAfter, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, versionsBefore, versionsAfter)

	// The stored versions match the binary, so no migration is left pending.
	require.Equal(t, app.ModuleManager.GetVersionMap(), versionsAfter)

	doneHeight, err := app.UpgradeKeeper.GetDoneHeight(ctx, upgradeName)
	require.NoError(t, err)
	require.EqualValues(t, upgradeHeight, doneHeight)
}
