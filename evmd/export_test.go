package evmd

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	abci "github.com/cometbft/cometbft/abci/types"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	cmttypes "github.com/cometbft/cometbft/types"

	testconstants "github.com/cosmos/evm/testutil/constants"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	"github.com/cosmos/cosmos-sdk/crypto/keys/ed25519"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// A zero-height export taken while a consensus key rotation is waiting to be
// applied starts the new chain with the validator still on its old key: the
// staking genesis carries the rotation as pending, and the validator list
// handed to CometBFT has to name the same key. The export is taken a few
// blocks in, because a chain at height 1 hides the difference (the rotation
// then applies after the height the list is written for either way).
func TestZeroHeightExportKeepsTheOldKeyOfAPendingConsKeyRotation(t *testing.T) {
	configurator := evmtypes.NewEVMConfigurator()
	configurator.ResetTestConfig()
	t.Cleanup(configurator.ResetTestConfig)

	chainID := testconstants.ExampleChainID
	app := Setup(t, chainID.ChainID, chainID.EVMChainID)

	blockTime := time.Now().UTC().Truncate(time.Second)
	for height := int64(1); height <= 5; height++ {
		_, err := app.FinalizeBlock(&abci.RequestFinalizeBlock{Height: height, Time: blockTime.Add(time.Duration(height) * time.Second)})
		require.NoError(t, err)
		_, err = app.Commit()
		require.NoError(t, err)
	}

	// The export reads the check state, so the rotation is written there.
	ctx := app.NewContextLegacy(true, cmtproto.Header{Height: app.LastBlockHeight()})
	validators, err := app.StakingKeeper.GetAllValidators(ctx)
	require.NoError(t, err)
	require.Len(t, validators, 1)
	valAddr, err := app.StakingKeeper.ValidatorAddressCodec().StringToBytes(validators[0].GetOperator())
	require.NoError(t, err)
	oldKey, err := validators[0].ConsPubKey()
	require.NoError(t, err)
	newKey := ed25519.GenPrivKey().PubKey()
	require.NoError(t, app.StakingKeeper.SetConsKeyRotation(ctx, valAddr, oldKey, newKey))

	exported, err := app.ExportAppStateAndValidators(true, nil, nil)
	require.NoError(t, err)
	require.Zero(t, exported.Height)

	require.Len(t, exported.Validators, 1)
	require.Equal(t, sdk.ConsAddress(oldKey.Address()).String(), sdk.ConsAddress(exported.Validators[0].Address).String(),
		"the exported validator list names the key the validator still signs with")

	var genesis GenesisState
	require.NoError(t, json.Unmarshal(exported.AppState, &genesis))
	var staking stakingtypes.GenesisState
	app.AppCodec().MustUnmarshalJSON(genesis[stakingtypes.ModuleName], &staking)
	require.Len(t, staking.PendingConsensusKeyRotations, 1, "the rotation is exported as pending")

	// And the exported genesis starts a chain: InitChain compares the
	// validators the staking module returns with the list it was given.
	configurator.ResetTestConfig()
	fresh, _ := setup(false, 5, chainID.ChainID, chainID.EVMChainID)
	validatorSet := make([]*cmttypes.Validator, len(exported.Validators))
	for i, validator := range exported.Validators {
		validatorSet[i] = cmttypes.NewValidator(validator.PubKey, validator.Power)
	}
	_, err = fresh.InitChain(&abci.RequestInitChain{
		Validators:      cmttypes.TM2PB.ValidatorUpdates(cmttypes.NewValidatorSet(validatorSet)),
		ConsensusParams: simtestutil.DefaultConsensusParams,
		AppStateBytes:   exported.AppState,
		ChainId:         chainID.ChainID,
		InitialHeight:   1,
	})
	require.NoError(t, err)
}
