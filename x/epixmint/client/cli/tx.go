package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/cosmos/evm/x/epixmint/types"

	"cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/client/tx"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/version"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
)

// NewTxCmd returns a root CLI command handler for epixmint transaction commands
func NewTxCmd() *cobra.Command {
	txCmd := &cobra.Command{
		Use:                        types.ModuleName,
		Short:                      "epixmint subcommands",
		DisableFlagParsing:         true,
		SuggestionsMinimumDistance: 2,
		RunE:                       client.ValidateCmd,
	}

	txCmd.AddCommand(
		NewUpdateParamsCmd(),
		NewSubmitUpdateParamsProposalCmd(),
	)
	return txCmd
}

// Flags of the update-params command. They carry the same names as the
// flags of the gov module's proposal commands.
const (
	FlagTitle     = "title"
	FlagSummary   = "summary"
	FlagDeposit   = "deposit"
	FlagMetadata  = "metadata"
	FlagExpedited = "expedited"
)

// NewUpdateParamsCmd returns a CLI command handler that submits a governance
// proposal with a MsgUpdateParams.
//
// MsgUpdateParams must be signed by the gov module account, so it cannot be
// sent as a transaction of its own. The command wraps it in a gov
// MsgSubmitProposal signed by the --from account.
func NewUpdateParamsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update-params [mint-denom] [initial-annual-mint-amount] [annual-reduction-rate] [block-time-seconds] [max-supply] [community-pool-rate] [staking-rewards-rate] [min-validator-self-delegation]",
		Short: "Submit a governance proposal to update the epixmint module parameters",
		Long: strings.TrimSpace(
			fmt.Sprintf(`Submit a governance proposal that updates the epixmint module parameters.

The proposal replaces the whole parameter set, so all eight parameters must be
given. Copy the ones you do not want to change from:
$ %s query epixmint params

Example (changes nothing, values are the mainnet defaults):
$ %s tx epixmint update-params aepix 10527000000000000000000000000 0.25 6 42000000000000000000000000000 0.02 0.98 1000000000000000000000000 \
    --title "Update EpixMint parameters" --summary "Why the change is needed" --deposit 1000000000000000000000aepix --from mykey

Add --generate-only to print the transaction instead of sending it.

Parameters:
- mint-denom: The denomination of the coin to mint (e.g., aepix). It cannot be changed
- initial-annual-mint-amount: The annual emission rate at the start of the schedule (in base units)
- annual-reduction-rate: The reduction of the emission rate per year (decimal, e.g., 0.25 for 25%%)
- block-time-seconds: The expected block time in seconds (e.g., 6)
- max-supply: The ceiling on the total supply of the mint denom (in base units)
- community-pool-rate: The rate of minted tokens sent to community pool (decimal, e.g., 0.02 for 2%%)
- staking-rewards-rate: The rate of minted tokens sent to staking rewards (decimal, e.g., 0.98 for 98%%)
- min-validator-self-delegation: The minimum self-delegation to create a validator (in base units)
`,
				version.AppName,
				version.AppName,
			),
		),
		Args: cobra.ExactArgs(8),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}

			// Parse arguments
			mintDenom := args[0]

			initialAnnualMintAmount, ok := math.NewIntFromString(args[1])
			if !ok {
				return fmt.Errorf("invalid initial annual mint amount: %s", args[1])
			}

			annualReductionRate, err := math.LegacyNewDecFromStr(args[2])
			if err != nil {
				return fmt.Errorf("invalid annual reduction rate: %s", args[2])
			}

			blockTimeSeconds, err := strconv.ParseUint(args[3], 10, 64)
			if err != nil {
				return fmt.Errorf("invalid block time seconds: %s", args[3])
			}

			maxSupply, ok := math.NewIntFromString(args[4])
			if !ok {
				return fmt.Errorf("invalid max supply: %s", args[4])
			}

			communityPoolRate, err := math.LegacyNewDecFromStr(args[5])
			if err != nil {
				return fmt.Errorf("invalid community pool rate: %s", args[5])
			}

			stakingRewardsRate, err := math.LegacyNewDecFromStr(args[6])
			if err != nil {
				return fmt.Errorf("invalid staking rewards rate: %s", args[6])
			}

			minValidatorSelfDelegation, ok := math.NewIntFromString(args[7])
			if !ok {
				return fmt.Errorf("invalid min validator self delegation: %s", args[7])
			}

			// Create the parameters with new dynamic structure
			params := types.Params{
				MintDenom:                  mintDenom,
				InitialAnnualMintAmount:    initialAnnualMintAmount,
				AnnualReductionRate:        annualReductionRate,
				BlockTimeSeconds:           blockTimeSeconds,
				MaxSupply:                  maxSupply,
				CommunityPoolRate:          communityPoolRate,
				StakingRewardsRate:         stakingRewardsRate,
				MinValidatorSelfDelegation: minValidatorSelfDelegation,
			}

			// Validate parameters
			if err := params.Validate(); err != nil {
				return fmt.Errorf("invalid parameters: %w", err)
			}

			// Get authority (governance module account)
			authority := authtypes.NewModuleAddress(govtypes.ModuleName)

			// Create the message
			msg := &types.MsgUpdateParams{
				Authority: authority.String(),
				Params:    params,
			}

			// Validate the message
			if err := msg.ValidateBasic(); err != nil {
				return err
			}

			// Wrap the message in a governance proposal
			title, err := cmd.Flags().GetString(FlagTitle)
			if err != nil {
				return err
			}
			if strings.TrimSpace(title) == "" {
				return fmt.Errorf("the --%s flag is required", FlagTitle)
			}

			summary, err := cmd.Flags().GetString(FlagSummary)
			if err != nil {
				return err
			}
			if strings.TrimSpace(summary) == "" {
				return fmt.Errorf("the --%s flag is required", FlagSummary)
			}

			depositStr, err := cmd.Flags().GetString(FlagDeposit)
			if err != nil {
				return err
			}
			deposit, err := sdk.ParseCoinsNormalized(depositStr)
			if err != nil {
				return fmt.Errorf("invalid deposit: %w", err)
			}

			metadata, err := cmd.Flags().GetString(FlagMetadata)
			if err != nil {
				return err
			}

			expedited, err := cmd.Flags().GetBool(FlagExpedited)
			if err != nil {
				return err
			}

			proposal, err := govv1.NewMsgSubmitProposal(
				[]sdk.Msg{msg},
				deposit,
				clientCtx.GetFromAddress().String(),
				metadata,
				title,
				summary,
				expedited,
			)
			if err != nil {
				return fmt.Errorf("invalid proposal: %w", err)
			}

			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), proposal)
		},
	}

	cmd.Flags().String(FlagTitle, "", "The proposal title")
	cmd.Flags().String(FlagSummary, "", "The proposal summary")
	cmd.Flags().String(FlagDeposit, "", "The deposit sent with the proposal (e.g., 1000000000000000000000aepix)")
	cmd.Flags().String(FlagMetadata, "", "The proposal metadata")
	cmd.Flags().Bool(FlagExpedited, false, "Submit the proposal as expedited")
	flags.AddTxFlagsToCmd(cmd)

	return cmd
}

// NewSubmitUpdateParamsProposalCmd returns a CLI command that explains how to
// submit an update params governance proposal from a JSON file. It sends
// nothing itself.
func NewSubmitUpdateParamsProposalCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "submit-update-params-proposal [proposal-file]",
		Short: "Show how to submit a proposal file that updates the epixmint module parameters",
		Long: strings.TrimSpace(
			fmt.Sprintf(`A proposal file that updates the epixmint module parameters is submitted
with the gov module:
$ %s tx gov submit-proposal proposal.json --from mykey

This command only prints that instruction. To build and submit the proposal
from the command line, use '%s tx epixmint update-params'.

The proposal file should be a JSON file with the following format. All eight
params must be present: a param left out of the file is read as zero.
%s
`,
				version.AppName,
				version.AppName,
				ProposalFileExample,
			),
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return fmt.Errorf("please use 'tx gov submit-proposal %s' instead", args[0])
		},
	}

	flags.AddTxFlagsToCmd(cmd)

	return cmd
}

// ProposalFileExample is the proposal file shown in the help of
// submit-update-params-proposal. The authority is the mainnet gov module
// account.
const ProposalFileExample = `{
  "messages": [
    {
      "@type": "/epixmint.v1.MsgUpdateParams",
      "authority": "epix10d07y265gmmuvt4z0w9aw880jnsr700j0fas3g",
      "params": {
        "mint_denom": "aepix",
        "initial_annual_mint_amount": "10527000000000000000000000000",
        "annual_reduction_rate": "0.250000000000000000",
        "block_time_seconds": "6",
        "max_supply": "42000000000000000000000000000",
        "community_pool_rate": "0.020000000000000000",
        "staking_rewards_rate": "0.980000000000000000",
        "min_validator_self_delegation": "1000000000000000000000000"
      }
    }
  ],
  "metadata": "Update EpixMint Parameters",
  "deposit": "1000000000000000000000aepix",
  "title": "Update EpixMint Parameters",
  "summary": "Update minting parameters for the epixmint module"
}`
