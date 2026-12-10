package cli_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/epixmint"
	"github.com/cosmos/evm/x/epixmint/client/cli"
	"github.com/cosmos/evm/x/epixmint/types"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	clitestutil "github.com/cosmos/cosmos-sdk/testutil/cli"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
)

// The eight positional arguments of update-params with the default values.
var defaultParamArgs = []string{
	"aepix",
	"10527000000000000000000000000",
	"0.25",
	"6",
	"42000000000000000000000000000",
	"0.02",
	"0.98",
	"1000000000000000000000000",
}

func testClientCtx() client.Context {
	encCfg := moduletestutil.MakeTestEncodingConfig(epixmint.AppModuleBasic{})
	govv1.RegisterInterfaces(encCfg.InterfaceRegistry)
	return client.Context{}.
		WithCodec(encCfg.Codec).
		WithTxConfig(encCfg.TxConfig).
		WithInterfaceRegistry(encCfg.InterfaceRegistry).
		WithChainID("test-1")
}

// update-params must produce a transaction the chain can accept: a gov
// proposal from the --from account that holds a MsgUpdateParams with all
// eight params and the gov module account as authority.
func TestUpdateParamsCmd(t *testing.T) {
	clientCtx := testClientCtx()
	from := sdk.AccAddress([]byte("proposer____________")).String()

	args := append([]string{}, defaultParamArgs...)
	args = append(args,
		"--"+cli.FlagTitle, "Update EpixMint parameters",
		"--"+cli.FlagSummary, "Keeps every value",
		"--"+cli.FlagDeposit, "1000000000000000000000aepix",
		"--"+flags.FlagFrom, from,
		"--"+flags.FlagGenerateOnly,
	)

	out, err := clitestutil.ExecTestCLICmd(clientCtx, cli.NewUpdateParamsCmd(), args)
	require.NoError(t, err)

	generated, err := clientCtx.TxConfig.TxJSONDecoder()(out.Bytes())
	require.NoError(t, err, out.String())
	msgs := generated.GetMsgs()
	require.Len(t, msgs, 1)

	proposal, ok := msgs[0].(*govv1.MsgSubmitProposal)
	require.True(t, ok, "expected a gov proposal, got %T", msgs[0])
	require.Equal(t, from, proposal.Proposer)
	require.Equal(t, "Update EpixMint parameters", proposal.Title)
	require.Equal(t, "Keeps every value", proposal.Summary)
	require.Equal(t, "1000000000000000000000aepix", sdk.NewCoins(proposal.InitialDeposit...).String())
	require.False(t, proposal.Expedited)

	inner, err := proposal.GetMsgs()
	require.NoError(t, err)
	require.Len(t, inner, 1)
	update, ok := inner[0].(*types.MsgUpdateParams)
	require.True(t, ok, "expected MsgUpdateParams, got %T", inner[0])
	require.Equal(t, authtypes.NewModuleAddress(govtypes.ModuleName).String(), update.Authority)
	require.Equal(t, types.DefaultParams(), update.Params)
	require.NoError(t, update.ValidateBasic())

	// Every param is in the generated JSON.
	var raw struct {
		Body struct {
			Messages []struct {
				Messages []struct {
					Params map[string]json.RawMessage `json:"params"`
				} `json:"messages"`
			} `json:"messages"`
		} `json:"body"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &raw), out.String())
	require.Len(t, raw.Body.Messages[0].Messages[0].Params, 8)
	require.Contains(t, raw.Body.Messages[0].Messages[0].Params, "min_validator_self_delegation")
}

func TestUpdateParamsCmd_Errors(t *testing.T) {
	clientCtx := testClientCtx()
	from := sdk.AccAddress([]byte("proposer____________")).String()

	proposalFlags := []string{
		"--" + cli.FlagTitle, "t",
		"--" + cli.FlagSummary, "s",
		"--" + cli.FlagDeposit, "1aepix",
		"--" + flags.FlagFrom, from,
		"--" + flags.FlagGenerateOnly,
	}
	withArg := func(index int, value string) []string {
		args := append([]string{}, defaultParamArgs...)
		args[index] = value
		return append(args, proposalFlags...)
	}

	testCases := []struct {
		name   string
		args   []string
		errMsg string
	}{
		{"seven params", append(append([]string{}, defaultParamArgs[:7]...), proposalFlags...), "accepts 8 arg(s), received 7"},
		{"zero min validator self delegation", withArg(7, "0"), "min validator self delegation must be positive"},
		{"min validator self delegation is not a number", withArg(7, "abc"), "invalid min validator self delegation"},
		{"initial amount above max supply", withArg(1, "42000000000000000000000000001"), "cannot exceed max supply"},
		{"rates do not sum to one", withArg(5, "0.5"), "must equal 1.0"},
		{
			"no title",
			append(append([]string{}, defaultParamArgs...), "--"+cli.FlagSummary, "s", "--"+flags.FlagFrom, from, "--"+flags.FlagGenerateOnly),
			"--title flag is required",
		},
		{
			"no summary",
			append(append([]string{}, defaultParamArgs...), "--"+cli.FlagTitle, "t", "--"+flags.FlagFrom, from, "--"+flags.FlagGenerateOnly),
			"--summary flag is required",
		},
		{
			"bad deposit",
			append(append([]string{}, defaultParamArgs...), "--"+cli.FlagTitle, "t", "--"+cli.FlagSummary, "s", "--"+cli.FlagDeposit, "12", "--"+flags.FlagFrom, from, "--"+flags.FlagGenerateOnly),
			"invalid deposit",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := clitestutil.ExecTestCLICmd(clientCtx, cli.NewUpdateParamsCmd(), tc.args)
			require.ErrorContains(t, err, tc.errMsg)
		})
	}
}

// The proposal file shown in the help must decode with the real field names,
// carry every param and name the mainnet gov module account.
func TestProposalFileExample(t *testing.T) {
	clientCtx := testClientCtx()

	require.Contains(t, cli.NewSubmitUpdateParamsProposalCmd().Long, cli.ProposalFileExample)

	var proposal struct {
		Messages []json.RawMessage `json:"messages"`
		Deposit  string            `json:"deposit"`
		Title    string            `json:"title"`
		Summary  string            `json:"summary"`
	}
	require.NoError(t, json.Unmarshal([]byte(cli.ProposalFileExample), &proposal))
	require.Len(t, proposal.Messages, 1)
	require.NotEmpty(t, proposal.Title)
	require.NotEmpty(t, proposal.Summary)
	_, err := sdk.ParseCoinsNormalized(proposal.Deposit)
	require.NoError(t, err)

	// The codec rejects unknown fields, so this fails on a wrong param name.
	var msg sdk.Msg
	require.NoError(t, clientCtx.Codec.UnmarshalInterfaceJSON(proposal.Messages[0], &msg))
	update, ok := msg.(*types.MsgUpdateParams)
	require.True(t, ok)
	require.Equal(t, types.DefaultParams(), update.Params)

	var raw struct {
		Params map[string]json.RawMessage `json:"params"`
	}
	require.NoError(t, json.Unmarshal(proposal.Messages[0], &raw))
	require.Len(t, raw.Params, 8)

	authority, err := sdk.GetFromBech32(update.Authority, "epix")
	require.NoError(t, err)
	require.Equal(t, authtypes.NewModuleAddress(govtypes.ModuleName).Bytes(), authority)
}
