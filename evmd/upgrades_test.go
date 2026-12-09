package evmd

import (
	"testing"

	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	evmtestutil "github.com/cosmos/evm/testutil"
	testconstants "github.com/cosmos/evm/testutil/constants"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	xidtypes "github.com/cosmos/evm/x/xid/types"

	"cosmossdk.io/core/header"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	upgradetypes "github.com/cosmos/cosmos-sdk/x/upgrade/types"
)

// Applying the v0.7.5 or the v0.7.6 upgrade must succeed and must not migrate
// any module, because neither release changes store keys, params or module
// consensus versions. v0.7.5 does nothing else. v0.7.6 also rebuilds the xID
// name tree and removes old attestations, which the tests below cover.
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

// From v0.7.6 xID precompile writes update the name tree incrementally, so the
// v0.7.6 handler rebuilds the tree once. A leaf the v0.7.5 Msg server gave to a
// mixed-case name ("Alice" while the record is "alice") must be gone after the
// upgrade, every name must have a leaf, and the name count must be right.
func TestUpgradeV076RebuildsXIDTree(t *testing.T) {
	configurator := evmtypes.NewEVMConfigurator()
	configurator.ResetTestConfig()
	t.Cleanup(configurator.ResetTestConfig)

	chainID := testconstants.ExampleChainID
	app := Setup(t, chainID.ChainID, chainID.EVMChainID)

	const upgradeHeight = 2
	ctx := app.NewContextLegacy(false, cmtproto.Header{Height: upgradeHeight, ChainID: chainID.ChainID}).
		WithHeaderInfo(header.Info{Height: upgradeHeight, ChainID: chainID.ChainID})

	app.XIDKeeper.SetTLDConfig(ctx, xidtypes.TLDConfig{Tld: "epix", Enabled: true, PriceTiers: []xidtypes.PriceTier{{MaxLength: 64, Price: math.NewInt(1)}}})
	owner := sdk.AccAddress([]byte("owner_______________"))
	require.NoError(t, evmtestutil.FundAccount(ctx, app.BankKeeper, owner, sdk.NewCoins(sdk.NewInt64Coin(testconstants.ExampleAttoDenom, 1000))))
	for _, name := range []string{"aaa", "bbb"} {
		_, err := app.XIDKeeper.RegisterNameRecord(ctx, owner, "epix", name)
		require.NoError(t, err)
	}
	app.XIDKeeper.RecomputeAndStoreStateDigest(ctx)
	// What v0.7.5 MsgRegisterName{Name: "Alice", Tld: "EPIX"} did.
	_, err := app.XIDKeeper.RegisterNameRecord(ctx, owner, "EPIX", "Alice")
	require.NoError(t, err)
	app.XIDKeeper.UpdateDomainInTree(ctx, "EPIX", "Alice")
	_, found := app.XIDKeeper.GetLeafIndex(ctx, "epix", "alice")
	require.False(t, found)

	plan := upgradetypes.Plan{Name: UpgradeName_v0_7_6, Height: upgradeHeight}
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, plan))

	_, found = app.XIDKeeper.GetLeafIndex(ctx, "EPIX", "Alice")
	require.False(t, found)
	for _, name := range []string{"aaa", "alice", "bbb"} {
		_, found = app.XIDKeeper.GetLeafIndex(ctx, "epix", name)
		require.True(t, found, name)
		_, err := app.XIDKeeper.GenerateProof(ctx, "epix", name)
		require.NoError(t, err, name)
	}
	digest, found := app.XIDKeeper.GetStateDigest(ctx)
	require.True(t, found)
	require.EqualValues(t, 3, digest.NumNames)
}

// Before v0.7.6 an xID precompile write stored the new digest without
// clearing the attestations of the one it replaced. The v0.7.6 handler
// removes those leftover sets and keeps the set of the current digest, which
// on a clean tree is the same before and after the rebuild.
func TestUpgradeV076PrunesOldXIDAttestations(t *testing.T) {
	configurator := evmtypes.NewEVMConfigurator()
	configurator.ResetTestConfig()
	t.Cleanup(configurator.ResetTestConfig)

	chainID := testconstants.ExampleChainID
	app := Setup(t, chainID.ChainID, chainID.EVMChainID)

	const upgradeHeight = 2
	ctx := app.NewContextLegacy(false, cmtproto.Header{Height: upgradeHeight, ChainID: chainID.ChainID}).
		WithHeaderInfo(header.Info{Height: upgradeHeight, ChainID: chainID.ChainID})

	app.XIDKeeper.SetTLDConfig(ctx, xidtypes.TLDConfig{Tld: "epix", Enabled: true, PriceTiers: []xidtypes.PriceTier{{MaxLength: 64, Price: math.NewInt(1)}}})
	owner := sdk.AccAddress([]byte("owner_______________"))
	require.NoError(t, evmtestutil.FundAccount(ctx, app.BankKeeper, owner, sdk.NewCoins(sdk.NewInt64Coin(testconstants.ExampleAttoDenom, 1000))))
	for _, name := range []string{"aaa", "bbb"} {
		_, err := app.XIDKeeper.RegisterNameRecord(ctx, owner, "epix", name)
		require.NoError(t, err)
	}

	attest := func(digest string) {
		app.XIDKeeper.SetAttestation(ctx, xidtypes.Attestation{ValidatorAddr: "epix1validator", Digest: digest, Signature: "auto:consensus", Height: 1})
		app.XIDKeeper.IncrementAttestationCount(ctx, digest)
		app.XIDKeeper.RecordSignedAttestation(ctx, xidtypes.Attestation{
			ValidatorAddr: "epixvalcons1validator", ValidatorConsAddr: "epixvalcons1validator",
			Digest: digest, Signature: "aabb", Height: 1, VotingPower: 100,
		})
		app.XIDKeeper.SetDigestBlockTime(ctx, digest, 1786934336)
	}

	// Two digests, the way a v0.7.5 precompile write moved from one to the next.
	oldDigest := app.XIDKeeper.RecomputeAndStoreStateDigest(ctx)
	attest(oldDigest)
	app.XIDKeeper.SetProfileRecord(ctx, "epix", "aaa", xidtypes.Profile{Bio: "hi"})
	currentDigest := app.XIDKeeper.RecomputeAndStoreStateDigest(ctx)
	require.NotEqual(t, oldDigest, currentDigest)
	attest(currentDigest)
	require.Len(t, app.XIDKeeper.GetAttestations(ctx, oldDigest), 2)

	plan := upgradetypes.Plan{Name: UpgradeName_v0_7_6, Height: upgradeHeight}
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, plan))

	require.Empty(t, app.XIDKeeper.GetAttestations(ctx, oldDigest))
	require.Zero(t, app.XIDKeeper.GetAttestationCount(ctx, oldDigest))
	_, found := app.XIDKeeper.GetDigestBlockTime(ctx, oldDigest)
	require.False(t, found)

	digest, found := app.XIDKeeper.GetStateDigest(ctx)
	require.True(t, found)
	require.Equal(t, currentDigest, digest.Digest)
	require.Len(t, app.XIDKeeper.GetAttestations(ctx, currentDigest), 2)
	require.EqualValues(t, 1, app.XIDKeeper.GetAttestationCount(ctx, currentDigest))
	_, found = app.XIDKeeper.GetDigestBlockTime(ctx, currentDigest)
	require.True(t, found)
}
