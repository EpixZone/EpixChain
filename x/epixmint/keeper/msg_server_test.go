package keeper_test

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/epixmint"
	"github.com/cosmos/evm/x/epixmint/types"

	"cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
)

// proposalFile mirrors the proposal JSON format read by
// `tx gov submit-proposal`.
type proposalFile struct {
	Messages []json.RawMessage `json:"messages,omitempty"`
	Metadata string            `json:"metadata"`
	Deposit  string            `json:"deposit"`
	Title    string            `json:"title"`
	Summary  string            `json:"summary"`
}

// paramFieldNames returns the JSON names of every field of Params.
func paramFieldNames(t *testing.T, cdc codec.Codec) []string {
	t.Helper()
	bz, err := cdc.MarshalJSON(&types.MsgUpdateParams{Params: types.DefaultParams()})
	require.NoError(t, err)
	var msg struct {
		Params map[string]json.RawMessage `json:"params"`
	}
	require.NoError(t, json.Unmarshal(bz, &msg))
	names := make([]string, 0, len(msg.Params))
	for name := range msg.Params {
		names = append(names, name)
	}
	sort.Strings(names)
	require.Len(t, names, 8)
	return names
}

func govCodec() (codec.Codec, codectypes.InterfaceRegistry) {
	encCfg := moduletestutil.MakeTestEncodingConfig(epixmint.AppModuleBasic{})
	govv1.RegisterInterfaces(encCfg.InterfaceRegistry)
	return encCfg.Codec, encCfg.InterfaceRegistry
}

// throughGov does what `tx gov submit-proposal <file>` and the chain do with
// one proposal message: decode the JSON on the client, pack it into a
// MsgSubmitProposal, send it over the wire, decode it on the node and run
// ValidateBasic on the inner message like the gov keeper does. It returns the
// message as the chain sees it together with the ValidateBasic result.
func throughGov(t *testing.T, cdc codec.Codec, reg codectypes.InterfaceRegistry, msgJSON []byte) (*types.MsgUpdateParams, error) {
	t.Helper()

	var clientMsg sdk.Msg
	require.NoError(t, cdc.UnmarshalInterfaceJSON(msgJSON, &clientMsg))

	proposer := authtypes.NewModuleAddress("proposer").String()
	submit, err := govv1.NewMsgSubmitProposal([]sdk.Msg{clientMsg}, sdk.NewCoins(), proposer, "m", "t", "s", false)
	require.NoError(t, err)

	bz, err := cdc.Marshal(submit)
	require.NoError(t, err)
	var onChain govv1.MsgSubmitProposal
	require.NoError(t, cdc.Unmarshal(bz, &onChain))
	require.NoError(t, onChain.UnpackInterfaces(reg))

	msgs, err := onChain.GetMsgs()
	require.NoError(t, err)
	require.Len(t, msgs, 1)
	inner, ok := msgs[0].(*types.MsgUpdateParams)
	require.True(t, ok)
	return inner, inner.ValidateBasic()
}

// updateParamsJSON builds a MsgUpdateParams JSON with the test gov authority.
func updateParamsJSON(params string) []byte {
	gov := authtypes.NewModuleAddress("gov").String()
	return []byte(`{"@type":"/epixmint.v1.MsgUpdateParams","authority":"` + gov + `","params":` + params + `}`)
}

// withAuthority replaces the authority of a MsgUpdateParams JSON.
func withAuthority(t *testing.T, msgJSON []byte, authority string) []byte {
	t.Helper()
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(msgJSON, &fields))
	bz, err := json.Marshal(authority)
	require.NoError(t, err)
	fields["authority"] = bz
	out, err := json.Marshal(fields)
	require.NoError(t, err)
	return out
}

func (s *KeeperTestSuite) TestUpdateParams_Authority() {
	s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))

	params := types.DefaultParams()
	params.BlockTimeSeconds = 3

	_, err := s.keeper.UpdateParams(s.ctx, &types.MsgUpdateParams{
		Authority: authtypes.NewModuleAddress("someone").String(),
		Params:    params,
	})
	s.Require().ErrorContains(err, "invalid authority")
	s.Require().Equal(types.DefaultParams(), s.keeper.GetParams(s.ctx))

	_, err = s.keeper.UpdateParams(s.ctx, &types.MsgUpdateParams{
		Authority: s.keeper.GetAuthority(),
		Params:    params,
	})
	s.Require().NoError(err)
	s.Require().Equal(params, s.keeper.GetParams(s.ctx))
}

// A field left out of the proposal JSON reaches the chain as zero. For the
// fields where zero is never a sane setting the proposal must be rejected and
// the stored params must stay as they are.
func (s *KeeperTestSuite) TestUpdateParams_LeftOutFieldsAreRejected() {
	cdc, reg := govCodec()

	testCases := []struct {
		name   string
		params string
		errMsg string
	}{
		{
			name: "min_validator_self_delegation left out",
			params: `{
				"mint_denom":"aepix",
				"initial_annual_mint_amount":"10527000000000000000000000000",
				"annual_reduction_rate":"0.250000000000000000",
				"block_time_seconds":2,
				"max_supply":"42000000000000000000000000000",
				"community_pool_rate":"0.020000000000000000",
				"staking_rewards_rate":"0.980000000000000000"}`,
			errMsg: "min validator self delegation must be positive",
		},
		{
			name: "initial_annual_mint_amount left out",
			params: `{
				"mint_denom":"aepix",
				"annual_reduction_rate":"0.250000000000000000",
				"block_time_seconds":6,
				"max_supply":"42000000000000000000000000000",
				"community_pool_rate":"0.020000000000000000",
				"staking_rewards_rate":"0.980000000000000000",
				"min_validator_self_delegation":"1000000000000000000000000"}`,
			errMsg: "initial annual mint amount must be positive",
		},
		{
			name: "max_supply left out",
			params: `{
				"mint_denom":"aepix",
				"initial_annual_mint_amount":"10527000000000000000000000000",
				"annual_reduction_rate":"0.250000000000000000",
				"block_time_seconds":6,
				"community_pool_rate":"0.020000000000000000",
				"staking_rewards_rate":"0.980000000000000000",
				"min_validator_self_delegation":"1000000000000000000000000"}`,
			errMsg: "max supply must be positive",
		},
		{
			name:   "only denom, block time and staking rate",
			params: `{"mint_denom":"aepix","block_time_seconds":6,"staking_rewards_rate":"1.000000000000000000"}`,
			errMsg: "initial annual mint amount must be positive",
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))

			inner, vbErr := throughGov(s.T(), cdc, reg, updateParamsJSON(tc.params))
			s.Require().ErrorContains(vbErr, tc.errMsg)

			// Even if the message got past ValidateBasic the keeper refuses it.
			_, err := s.keeper.UpdateParams(s.ctx, inner)
			s.Require().ErrorContains(err, tc.errMsg)
			s.Require().Equal(types.DefaultParams(), s.keeper.GetParams(s.ctx))
		})
	}
}

// The example proposal in docs/ must carry every param, pass validation after
// the trip through governance and leave the fields it does not mean to change
// at their mainnet values.
func (s *KeeperTestSuite) TestUpdateParams_DocsExampleProposal() {
	cdc, reg := govCodec()
	want := paramFieldNames(s.T(), cdc)

	bz, err := os.ReadFile("../../../docs/epixmint-governance-proposal-example.json")
	s.Require().NoError(err)
	var prop proposalFile
	s.Require().NoError(json.Unmarshal(bz, &prop))
	s.Require().Len(prop.Messages, 1)

	var raw struct {
		Authority string                     `json:"authority"`
		Params    map[string]json.RawMessage `json:"params"`
	}
	s.Require().NoError(json.Unmarshal(prop.Messages[0], &raw))
	for _, name := range want {
		s.Require().Contains(raw.Params, name, "the example proposal leaves out %s", name)
	}

	// The example names the mainnet gov module account.
	authority, err := sdk.GetFromBech32(raw.Authority, "epix")
	s.Require().NoError(err)
	s.Require().Equal(authtypes.NewModuleAddress("gov").Bytes(), authority)

	s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))

	inner, vbErr := throughGov(s.T(), cdc, reg, withAuthority(s.T(), prop.Messages[0], s.keeper.GetAuthority()))
	s.Require().NoError(vbErr)
	_, err = s.keeper.UpdateParams(s.ctx, inner)
	s.Require().NoError(err)

	got := s.keeper.GetParams(s.ctx)
	expected := types.DefaultParams()
	expected.BlockTimeSeconds = 2
	s.Require().Equal(expected, got)
	s.Require().Equal(types.DefaultParams().MinValidatorSelfDelegation, s.keeper.GetMinValidatorSelfDelegation(s.ctx))
}

// Every MsgUpdateParams example in the governance guide must carry every
// param too.
func TestGovernanceGuideExamplesCarryEveryParam(t *testing.T) {
	cdc, _ := govCodec()
	want := paramFieldNames(t, cdc)

	guide, err := os.ReadFile("../../../docs/governance-guide.md")
	require.NoError(t, err)

	blocks := regexp.MustCompile("(?s)```json\n(.*?)```").FindAllSubmatch(guide, -1)
	checked := 0
	for _, block := range blocks {
		var prop proposalFile
		if err := json.Unmarshal(block[1], &prop); err != nil || len(prop.Messages) == 0 {
			continue
		}
		for _, msg := range prop.Messages {
			var raw struct {
				Type   string                     `json:"@type"`
				Params map[string]json.RawMessage `json:"params"`
			}
			require.NoError(t, json.Unmarshal(msg, &raw))
			if raw.Type != "/epixmint.v1.MsgUpdateParams" {
				continue
			}
			for _, name := range want {
				require.Contains(t, raw.Params, name, "a governance guide example leaves out %s", name)
			}
			checked++
		}
	}
	require.GreaterOrEqual(t, checked, 2, "expected the guide to hold at least two MsgUpdateParams examples")
}

// initial_annual_mint_amount with extra digits must not get into the store.
func (s *KeeperTestSuite) TestUpdateParams_InitialAmountAboveMaxSupply() {
	s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))

	params := types.DefaultParams()
	params.InitialAnnualMintAmount = params.InitialAnnualMintAmount.MulRaw(1000)

	_, err := s.keeper.UpdateParams(s.ctx, &types.MsgUpdateParams{Authority: s.keeper.GetAuthority(), Params: params})
	s.Require().ErrorContains(err, "cannot exceed max supply")
	s.Require().Equal(types.DefaultParams(), s.keeper.GetParams(s.ctx))

	s.Require().ErrorContains(s.keeper.SetParams(s.ctx, params), "cannot exceed max supply")
}

// mint_denom is fixed once the chain has params. Genesis may still pick any
// valid denom.
func (s *KeeperTestSuite) TestUpdateParams_MintDenomCannotChange() {
	custom := types.DefaultParams()
	custom.MintDenom = "uepix"
	s.Require().NoError(s.keeper.SetParams(s.ctx, custom), "genesis can use another denom")

	s.SetupTest()
	s.Require().NoError(s.keeper.SetParams(s.ctx, types.DefaultParams()))

	params := types.DefaultParams()
	params.MintDenom = "aepx"
	s.Require().NoError(params.Validate(), "the typo is a valid denom on its own")

	_, err := s.keeper.UpdateParams(s.ctx, &types.MsgUpdateParams{Authority: s.keeper.GetAuthority(), Params: params})
	s.Require().ErrorContains(err, "mint_denom cannot be changed")
	s.Require().Equal("aepix", s.keeper.GetParams(s.ctx).MintDenom)

	// The next block still mints aepix and nothing else.
	supply, _ := math.NewIntFromString("1000000000000000000000000000")
	s.bankKeeper.SetSupply("aepix", supply)
	s.Require().NoError(s.keeper.MintCoins(s.ctx))
	s.Require().True(s.bankKeeper.MintCalled)
	s.Require().Equal("aepix", s.bankKeeper.LastMintedDenom)

	// Changing other fields with the same denom still works.
	params = types.DefaultParams()
	params.BlockTimeSeconds = 3
	_, err = s.keeper.UpdateParams(s.ctx, &types.MsgUpdateParams{Authority: s.keeper.GetAuthority(), Params: params})
	s.Require().NoError(err)
}
