package integration

import (
	"encoding/base64"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	stakingprecompile "github.com/cosmos/evm/precompiles/staking"
	basefactory "github.com/cosmos/evm/testutil/integration/base/factory"
	"github.com/cosmos/evm/testutil/integration/evm/factory"
	"github.com/cosmos/evm/testutil/integration/evm/grpc"
	"github.com/cosmos/evm/testutil/keyring"
	testutiltypes "github.com/cosmos/evm/testutil/types"
	epixminttypes "github.com/cosmos/evm/x/epixmint/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	sdkmath "cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/crypto/keys/ed25519"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/authz"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// The network minimum validator self-delegation must hold for every way a
// MsgCreateValidator can reach the staking module: as a plain transaction,
// inside an authz MsgExec and through the EVM staking precompile. A validator
// at the minimum must still be accepted on all three, and the genesis
// validators, which are below the minimum, must not be affected.
func TestEpixMintMinValidatorSelfDelegationOnEveryPath(t *testing.T) {
	// 1000 tokens: high enough to tell apart from the genesis validators'
	// min_self_delegation of 0, low enough for the prefunded test accounts.
	networkMin := sdkmath.NewIntWithDecimal(1000, 18)
	belowMin := sdkmath.NewIntWithDecimal(1, 18)

	kr := keyring.New(6)
	nw, app := epixmintNetwork(t, kr, func(params *epixminttypes.Params) {
		// No minting, so balances only move by what the test does.
		params.InitialAnnualMintAmount = sdkmath.OneInt()
		params.MinValidatorSelfDelegation = networkMin
	})
	txFactory := factory.New(nw, grpc.NewIntegrationHandler(nw))

	require.Equal(t, networkMin.String(), app.EpixMintKeeper.GetMinValidatorSelfDelegation(nw.GetContext()).String())

	// The chain started although every genesis validator is below the minimum.
	genesisValidators, err := app.StakingKeeper.GetAllValidators(nw.GetContext())
	require.NoError(t, err)
	require.NotEmpty(t, genesisValidators)
	for _, validator := range genesisValidators {
		require.True(t, validator.MinSelfDelegation.LT(networkMin), "genesis validator is expected to be below the minimum")
		require.True(t, validator.IsBonded())
	}

	bondDenom, err := app.StakingKeeper.BondDenom(nw.GetContext())
	require.NoError(t, err)

	commission := stakingtypes.NewCommissionRates(
		sdkmath.LegacyNewDecWithPrec(1, 1), sdkmath.LegacyNewDecWithPrec(1, 1), sdkmath.LegacyNewDecWithPrec(1, 1),
	)
	createValidatorMsg := func(operator sdk.AccAddress, amount sdkmath.Int) *stakingtypes.MsgCreateValidator {
		msg, err := stakingtypes.NewMsgCreateValidator(
			sdk.ValAddress(operator).String(),
			ed25519.GenPrivKey().PubKey(),
			sdk.NewCoin(bondDenom, amount),
			stakingtypes.NewDescription("test", "", "", "", ""),
			commission,
			amount, // min_self_delegation equal to the self-delegation
		)
		require.NoError(t, err)
		return msg
	}

	gas := uint64(1_000_000)
	sendCosmos := func(account int, msg sdk.Msg) (uint32, string) {
		res, err := txFactory.CommitCosmosTx(kr.GetPrivKey(account), basefactory.CosmosTxArgs{Msgs: []sdk.Msg{msg}, Gas: &gas})
		require.NoError(t, err)
		return res.Code, res.Log
	}

	precompileAddr := common.HexToAddress(evmtypes.StakingPrecompileAddress)
	sendPrecompile := func(account int, amount sdkmath.Int) (ok bool, log string) {
		res, err := txFactory.ExecuteContractCall(
			kr.GetPrivKey(account),
			evmtypes.EvmTxArgs{To: &precompileAddr, GasLimit: 500_000},
			testutiltypes.CallArgs{
				ContractABI: stakingprecompile.ABI,
				MethodName:  stakingprecompile.CreateValidatorMethod,
				Args: []interface{}{
					stakingprecompile.Description{Moniker: "test-evm"},
					stakingprecompile.Commission{
						Rate:          big.NewInt(100000000000000000),
						MaxRate:       big.NewInt(100000000000000000),
						MaxChangeRate: big.NewInt(100000000000000000),
					},
					amount.BigInt(), // minSelfDelegation
					kr.GetAddr(account),
					base64.StdEncoding.EncodeToString(ed25519.GenPrivKey().PubKey().Bytes()),
					amount.BigInt(), // value
				},
			},
		)
		if err != nil {
			return false, err.Error()
		}
		return res.IsOK(), res.Log
	}

	validatorOf := func(account int) (stakingtypes.Validator, error) {
		return app.StakingKeeper.GetValidator(nw.GetContext(), sdk.ValAddress(kr.GetAccAddr(account)))
	}
	requireNoValidator := func(t *testing.T, account int) {
		t.Helper()
		_, err := validatorOf(account)
		require.ErrorIs(t, err, stakingtypes.ErrNoValidatorFound)
	}
	requireValidator := func(t *testing.T, account int, amount sdkmath.Int) {
		t.Helper()
		require.NoError(t, nw.NextBlock())
		validator, err := validatorOf(account)
		require.NoError(t, err)
		require.Equal(t, amount.String(), validator.Tokens.String())
		require.Equal(t, amount.String(), validator.MinSelfDelegation.String())
	}

	t.Run("plain transaction below the minimum is rejected", func(t *testing.T) {
		code, log := sendCosmos(0, createValidatorMsg(kr.GetAccAddr(0), belowMin))
		require.NotZero(t, code)
		require.Contains(t, log, "below the network minimum")
		requireNoValidator(t, 0)
	})

	t.Run("authz MsgExec below the minimum is rejected", func(t *testing.T) {
		// The operator executes its own message, so no grant is needed.
		operator := kr.GetAccAddr(0)
		exec := authz.NewMsgExec(operator, []sdk.Msg{createValidatorMsg(operator, belowMin)})
		code, log := sendCosmos(0, &exec)
		require.NotZero(t, code, "MsgExec must not get a validator in below the minimum")
		require.Contains(t, log, "must be at least the network minimum")
		requireNoValidator(t, 0)
	})

	t.Run("staking precompile below the minimum is rejected", func(t *testing.T) {
		ok, log := sendPrecompile(1, belowMin)
		require.False(t, ok, "the precompile must not get a validator in below the minimum")
		require.Contains(t, log, "must be at least the network minimum")
		require.NoError(t, nw.NextBlock())
		requireNoValidator(t, 1)
	})

	t.Run("staking precompile with 1 base unit is rejected", func(t *testing.T) {
		ok, _ := sendPrecompile(1, sdkmath.OneInt())
		require.False(t, ok)
		require.NoError(t, nw.NextBlock())
		requireNoValidator(t, 1)
	})

	t.Run("plain transaction at the minimum is accepted", func(t *testing.T) {
		code, log := sendCosmos(2, createValidatorMsg(kr.GetAccAddr(2), networkMin))
		require.Zero(t, code, log)
		requireValidator(t, 2, networkMin)
	})

	t.Run("authz MsgExec at the minimum is accepted", func(t *testing.T) {
		operator := kr.GetAccAddr(3)
		exec := authz.NewMsgExec(operator, []sdk.Msg{createValidatorMsg(operator, networkMin)})
		code, log := sendCosmos(3, &exec)
		require.Zero(t, code, log)
		requireValidator(t, 3, networkMin)
	})

	t.Run("staking precompile at the minimum is accepted", func(t *testing.T) {
		ok, log := sendPrecompile(4, networkMin)
		require.True(t, ok, log)
		requireValidator(t, 4, networkMin)
	})

	// The genesis validators are still there and still bonded.
	for _, validator := range genesisValidators {
		operator, err := sdk.ValAddressFromBech32(validator.OperatorAddress)
		require.NoError(t, err)
		current, err := app.StakingKeeper.GetValidator(nw.GetContext(), operator)
		require.NoError(t, err)
		require.True(t, current.IsBonded())
	}
}
