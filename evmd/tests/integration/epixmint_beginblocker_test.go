package integration

import (
	"testing"

	"github.com/stretchr/testify/require"

	evm "github.com/cosmos/evm"
	"github.com/cosmos/evm/evmd"
	testapp "github.com/cosmos/evm/testutil/app"
	testconstants "github.com/cosmos/evm/testutil/constants"
	basefactory "github.com/cosmos/evm/testutil/integration/base/factory"
	"github.com/cosmos/evm/testutil/integration/evm/factory"
	"github.com/cosmos/evm/testutil/integration/evm/grpc"
	"github.com/cosmos/evm/testutil/integration/evm/network"
	"github.com/cosmos/evm/testutil/keyring"
	epixminttypes "github.com/cosmos/evm/x/epixmint/types"

	sdkmath "cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/crypto/keys/ed25519"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// epixmintNetwork starts a test network with the given epixmint params and
// returns the app behind it.
func epixmintNetwork(t *testing.T, kr keyring.Keyring, change func(params *epixminttypes.Params)) (*network.UnitTestNetwork, *evmd.EVMD) {
	t.Helper()

	var app *evmd.EVMD
	create := func(chainID string, evmChainID uint64, opts ...func(*baseapp.BaseApp)) evm.EvmApp {
		created := CreateEvmd(chainID, evmChainID, opts...)
		app = created.(*evmd.EVMD)
		return testapp.NewEvmAppAdapter(created)
	}

	epixmintGen := epixminttypes.DefaultGenesisState()
	epixmintGen.Params.MintDenom = testconstants.ExampleAttoDenom
	change(&epixmintGen.Params)

	nw := network.NewUnitTestNetwork(create,
		network.WithPreFundedAccounts(kr.GetAllAccAddrs()...),
		network.WithCustomGenesis(network.CustomGenesisState{epixminttypes.ModuleName: epixmintGen}),
	)
	require.NotNil(t, app)
	return nw, app
}

// The work the epixmint BeginBlocker does per block must depend on the bonded
// set only. Validator records that are not bonded must not make it more
// expensive, and only bonded validators may be paid.
func TestEpixMintBeginBlockerCostDoesNotGrowWithUnbondedValidators(t *testing.T) {
	const dustValidators = 60

	kr := keyring.New(dustValidators)
	nw, app := epixmintNetwork(t, kr, func(params *epixminttypes.Params) {
		// Default emission, so the BeginBlocker mints and pays validators.
		// A minimum of 1 lets the test create validators that never bond.
		params.MinValidatorSelfDelegation = sdkmath.OneInt()
	})
	txFactory := factory.New(nw, grpc.NewIntegrationHandler(nw))

	bondDenom, err := app.StakingKeeper.BondDenom(nw.GetContext())
	require.NoError(t, err)

	// beginBlockerGas returns the store gas one BeginBlocker run is charged.
	beginBlockerGas := func() uint64 {
		ctx, _ := nw.GetContext().WithGasMeter(storetypes.NewInfiniteGasMeter()).CacheContext()
		require.NoError(t, app.EpixMintKeeper.BeginBlocker(ctx))
		return ctx.GasMeter().GasConsumed()
	}

	// bondedByScan lists the bonded validators the way the BeginBlocker used
	// to find them: a scan over every record.
	bondedByScan := func() (operators []string, total sdkmath.Int) {
		all, err := app.StakingKeeper.GetAllValidators(nw.GetContext())
		require.NoError(t, err)
		total = sdkmath.ZeroInt()
		for _, validator := range all {
			if validator.IsBonded() {
				operators = append(operators, validator.OperatorAddress)
				total = total.Add(validator.GetTokens())
			}
		}
		return operators, total
	}

	// paidValidators runs one BeginBlocker and lists whose outstanding
	// rewards grew, in store order.
	paidValidators := func() []string {
		ctx, _ := nw.GetContext().CacheContext()
		all, err := app.StakingKeeper.GetAllValidators(ctx)
		require.NoError(t, err)

		rewards := func() map[string]sdk.DecCoins {
			out := map[string]sdk.DecCoins{}
			for _, validator := range all {
				operator, err := sdk.ValAddressFromBech32(validator.OperatorAddress)
				require.NoError(t, err)
				if outstanding, err := app.DistrKeeper.GetValidatorOutstandingRewards(ctx, operator); err == nil {
					out[validator.OperatorAddress] = outstanding.Rewards
				}
			}
			return out
		}

		before := rewards()
		require.NoError(t, app.EpixMintKeeper.BeginBlocker(ctx))
		after := rewards()

		var paid []string
		for _, validator := range all {
			if !after[validator.OperatorAddress].Sub(before[validator.OperatorAddress]).IsZero() {
				paid = append(paid, validator.OperatorAddress)
			}
		}
		return paid
	}

	baseGas := beginBlockerGas()
	baseBonded, _ := bondedByScan()
	require.NotEmpty(t, baseBonded)
	require.Equal(t, baseBonded, paidValidators(), "every bonded validator is paid, in store order")

	// Create validators with 1 base unit each. They have no consensus power,
	// never bond and are never removed.
	commission := stakingtypes.NewCommissionRates(
		sdkmath.LegacyNewDecWithPrec(1, 1), sdkmath.LegacyNewDecWithPrec(1, 1), sdkmath.LegacyNewDecWithPrec(1, 1),
	)
	gasLimit := uint64(400_000)
	var txs [][]byte
	for i := 0; i < dustValidators; i++ {
		msg, err := stakingtypes.NewMsgCreateValidator(
			sdk.ValAddress(kr.GetAccAddr(i)).String(),
			ed25519.GenPrivKey().PubKey(),
			sdk.NewCoin(bondDenom, sdkmath.OneInt()),
			stakingtypes.NewDescription("dust", "", "", "", ""),
			commission,
			sdkmath.OneInt(),
		)
		require.NoError(t, err)
		signed, err := txFactory.BuildCosmosTx(kr.GetPrivKey(i), basefactory.CosmosTxArgs{Msgs: []sdk.Msg{msg}, Gas: &gasLimit})
		require.NoError(t, err)
		bz, err := txFactory.EncodeTx(signed)
		require.NoError(t, err)
		txs = append(txs, bz)
	}
	res, err := nw.NextBlockWithTxs(txs...)
	require.NoError(t, err)
	require.Len(t, res.TxResults, dustValidators)
	for _, txResult := range res.TxResults {
		require.Zero(t, txResult.Code, txResult.Log)
	}
	for i := 0; i < 3; i++ {
		require.NoError(t, nw.NextBlock())
	}

	all, err := app.StakingKeeper.GetAllValidators(nw.GetContext())
	require.NoError(t, err)
	require.Len(t, all, len(baseBonded)+dustValidators)
	for i := 0; i < dustValidators; i++ {
		validator, err := app.StakingKeeper.GetValidator(nw.GetContext(), sdk.ValAddress(kr.GetAccAddr(i)))
		require.NoError(t, err)
		require.Equal(t, stakingtypes.Unbonded, validator.Status)
	}

	// Same bonded set, same validators paid, in the same order.
	bonded, _ := bondedByScan()
	require.Equal(t, baseBonded, bonded)
	require.Equal(t, baseBonded, paidValidators())

	// A scan over every record cost about 800 gas per extra record, which
	// would be about 48,000 here. Reading the bonded set costs the same as
	// before, give or take the size of the numbers that are written.
	gas := beginBlockerGas()
	t.Logf("BeginBlocker store gas: %d with %d records, %d with %d records", baseGas, len(baseBonded), gas, len(all))
	require.Less(t, gas, baseGas+5_000, "BeginBlocker cost grew with unbonded validator records")
}
