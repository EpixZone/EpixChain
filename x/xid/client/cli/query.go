package cli

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/cosmos/evm/x/xid/types"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/types/query"
)

// queryPageSize is the largest page the xID query server returns. A larger
// limit is cut down to it.
const queryPageSize = 10

// addPaginationFlags adds the pagination flags to a paged query command, with
// the server's page size as the default limit so that --page counts in pages
// of that size.
func addPaginationFlags(cmd *cobra.Command, what string) {
	flags.AddPaginationFlagsToCmd(cmd, what)
	limit := cmd.Flags().Lookup(flags.FlagLimit)
	limit.DefValue = strconv.Itoa(queryPageSize)
	_ = limit.Value.Set(limit.DefValue)
}

// readPageRequest builds the page request from the pagination flags.
// --page-key takes the next_key of the previous page as it is printed, in
// base64.
func readPageRequest(cmd *cobra.Command) (*query.PageRequest, error) {
	flagSet, err := client.FlagSetWithPageKeyDecoded(cmd.Flags())
	if err != nil {
		return nil, err
	}
	// The server cuts the limit to queryPageSize but keeps the offset, and a
	// limit of 0 means queryPageSize to it. --page is turned into an offset
	// here, so it has to count in the limit the server will use. Without
	// this, --limit 50 --page 2 skipped records 10 to 49.
	if limit, _ := flagSet.GetUint64(flags.FlagLimit); limit == 0 || limit > queryPageSize {
		if err := flagSet.Set(flags.FlagLimit, strconv.Itoa(queryPageSize)); err != nil {
			return nil, err
		}
	}
	return client.ReadPageRequest(flagSet)
}

// NewQueryCmd returns the xid module's root query command
func NewQueryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:                        types.ModuleName,
		Short:                      "xID identity and DNS query subcommands",
		DisableFlagParsing:         true,
		SuggestionsMinimumDistance: 2,
		RunE:                       client.ValidateCmd,
	}

	cmd.AddCommand(
		NewResolveNameCmd(),
		NewReverseResolveCmd(),
		NewGetProfileCmd(),
		NewGetDNSRecordsCmd(),
		NewGetTLDCmd(),
		NewListTLDsCmd(),
		NewGetNamesByOwnerCmd(),
		NewParamsCmd(),
		NewGetRegistrationFeeCmd(),
		NewListAllNamesCmd(),
		NewGetStatsCmd(),
		NewGetLinkedIdentitiesCmd(),
		NewReverseResolveByIdentityCmd(),
		NewRlnRosterCmd(),
		NewStateDigestCmd(),
		NewAttestationsCmd(),
		NewStateSnapshotCmd(),
		NewResolveWithProofCmd(),
	)
	return cmd
}

// NewResolveNameCmd returns the command for resolving a name
func NewResolveNameCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "resolve [name] [tld]",
		Short: "Resolve a name to an owner address (e.g., resolve alice epix)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.ResolveName(cmd.Context(), &types.QueryResolveNameRequest{
				Name: args[0],
				Tld:  args[1],
			})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// NewReverseResolveCmd returns the command for reverse resolving an address
func NewReverseResolveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reverse-resolve [address]",
		Short: "Find the primary name for an address",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.ReverseResolve(cmd.Context(), &types.QueryReverseResolveRequest{
				Address: args[0],
			})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// NewGetProfileCmd returns the command for getting a profile
func NewGetProfileCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "profile [name] [tld]",
		Short: "Get the profile for a name",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.GetProfile(cmd.Context(), &types.QueryGetProfileRequest{
				Name: args[0],
				Tld:  args[1],
			})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// NewGetDNSRecordsCmd returns the command for getting DNS records
func NewGetDNSRecordsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dns-records [name] [tld]",
		Short: "Get all DNS records for a name",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.GetDNSRecords(cmd.Context(), &types.QueryGetDNSRecordsRequest{
				Name: args[0],
				Tld:  args[1],
			})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// NewGetTLDCmd returns the command for getting a TLD config
func NewGetTLDCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tld [name]",
		Short: "Get the configuration for a TLD",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.GetTLD(cmd.Context(), &types.QueryGetTLDRequest{
				Tld: args[0],
			})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// NewListTLDsCmd returns the command for listing TLDs
func NewListTLDsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tlds",
		Short: "List all registered TLDs",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.ListTLDs(cmd.Context(), &types.QueryListTLDsRequest{})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// NewGetNamesByOwnerCmd returns the command for listing names by owner
func NewGetNamesByOwnerCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "names-by-owner [address]",
		Short: "List the names owned by an address, 10 per page",
		Long: `List the names owned by an address. The server returns at most 10 names per
page. When there are more, the output has pagination.next_key: pass it to
--page-key to get the next page, or use --page.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}
			pageReq, err := readPageRequest(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.GetNamesByOwner(cmd.Context(), &types.QueryGetNamesByOwnerRequest{
				Owner:      args[0],
				Pagination: pageReq,
			})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	addPaginationFlags(cmd, "names")
	return cmd
}

// NewParamsCmd returns the command for querying module params
func NewParamsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "params",
		Short: "Get the xID module parameters",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.Params(cmd.Context(), &types.QueryParamsRequest{})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// NewGetRegistrationFeeCmd returns the command for checking registration fees
func NewGetRegistrationFeeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "registration-fee [name] [tld]",
		Short: "Get the registration fee for a name under a TLD",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.GetRegistrationFee(cmd.Context(), &types.QueryGetRegistrationFeeRequest{
				Name: args[0],
				Tld:  args[1],
			})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// NewListAllNamesCmd returns the command for listing every registered name
func NewListAllNamesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "all-names",
		Short: "List all registered names, 10 per page",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}
			pageReq, err := readPageRequest(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.ListAllNames(cmd.Context(), &types.QueryListAllNamesRequest{Pagination: pageReq})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	addPaginationFlags(cmd, "names")
	return cmd
}

// NewGetStatsCmd returns the command for the name and burned fee totals
func NewGetStatsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stats",
		Short: "Get the number of names and the fees burned, in total and per TLD",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.GetStats(cmd.Context(), &types.QueryGetStatsRequest{})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// NewGetLinkedIdentitiesCmd returns the command for listing a name's linked identities
func NewGetLinkedIdentitiesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "identities [name] [tld]",
		Short: "List the linked identities of a name, active and revoked",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.GetLinkedIdentities(cmd.Context(), &types.QueryGetLinkedIdentitiesRequest{
				Name: args[0],
				Tld:  args[1],
			})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// NewReverseResolveByIdentityCmd returns the command that looks up the name
// an identity address is linked to
func NewReverseResolveByIdentityCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reverse-identity [address]",
		Short: "Find the name a linked identity address belongs to",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.ReverseResolveByIdentity(cmd.Context(), &types.QueryReverseResolveByIdentityRequest{
				Address: args[0],
			})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// NewRlnRosterCmd returns the command for listing the RLN roster
func NewRlnRosterCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rln-roster",
		Short: "List the RLN commitments of active linked identities, 10 per page",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}
			pageReq, err := readPageRequest(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.RlnRoster(cmd.Context(), &types.QueryRlnRosterRequest{Pagination: pageReq})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	addPaginationFlags(cmd, "roster entries")
	return cmd
}

// NewStateDigestCmd returns the command for the current xID state digest
func NewStateDigestCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "state-digest",
		Short: "Get the current xID state digest",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.QueryStateDigest(cmd.Context(), &types.QueryStateDigestRequest{})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// NewAttestationsCmd returns the command for the attestations of a state digest
func NewAttestationsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "attestations [digest]",
		Short: "List the validator attestations of a state digest (the current one when left out)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			req := &types.QueryAttestationsRequest{}
			if len(args) == 1 {
				req.Digest = args[0]
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.QueryAttestations(cmd.Context(), req)
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// NewStateSnapshotCmd returns the command for the full state of every name
func NewStateSnapshotCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "state-snapshot",
		Short: "List the full state of every name with the current digest, 10 names per page",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}
			pageReq, err := readPageRequest(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.QueryStateSnapshot(cmd.Context(), &types.QueryStateSnapshotRequest{Pagination: pageReq})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	addPaginationFlags(cmd, "names")
	return cmd
}

// NewResolveWithProofCmd returns the command for a name's state with its Merkle proof
func NewResolveWithProofCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "resolve-with-proof [name] [tld]",
		Short: "Get the full state of a name with a Merkle proof against the state digest",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}

			queryClient := types.NewQueryClient(clientCtx)
			res, err := queryClient.ResolveWithProof(cmd.Context(), &types.QueryResolveWithProofRequest{
				Name: args[0],
				Tld:  args[1],
			})
			if err != nil {
				return err
			}

			return clientCtx.PrintProto(res)
		},
	}

	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}
