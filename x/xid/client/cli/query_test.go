package cli

import (
	"encoding/base64"
	"reflect"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/xid/types"

	"github.com/cosmos/cosmos-sdk/client/flags"
)

func subCommands(cmd *cobra.Command) map[string]*cobra.Command {
	out := map[string]*cobra.Command{}
	for _, sub := range cmd.Commands() {
		out[sub.Name()] = sub
	}
	return out
}

// The paged queries take the pagination flags. The server returns at most 10
// records per page, so without them the rest could not be reached.
func TestPagedQueries_ReadThePaginationFlags(t *testing.T) {
	for name, newCmd := range map[string]func() *cobra.Command{
		"names-by-owner": NewGetNamesByOwnerCmd,
		"all-names":      NewListAllNamesCmd,
		"rln-roster":     NewRlnRosterCmd,
		"state-snapshot": NewStateSnapshotCmd,
	} {
		t.Run(name, func(t *testing.T) {
			// no flags: the first page of the server's page size
			cmd := newCmd()
			require.NoError(t, cmd.ParseFlags(nil))
			pageReq, err := readPageRequest(cmd)
			require.NoError(t, err)
			require.Empty(t, pageReq.Key)
			require.EqualValues(t, 0, pageReq.Offset)
			require.EqualValues(t, queryPageSize, pageReq.Limit)

			// the next_key of a page, as the CLI prints it, leads to the next one
			nextKey := []byte{0x00, 0xff, 'e', 'p', 'i', 'x'}
			cmd = newCmd()
			require.NoError(t, cmd.ParseFlags([]string{"--" + flags.FlagPageKey, base64.StdEncoding.EncodeToString(nextKey)}))
			pageReq, err = readPageRequest(cmd)
			require.NoError(t, err)
			require.Equal(t, nextKey, pageReq.Key)

			// --page counts in pages of the server's size
			cmd = newCmd()
			require.NoError(t, cmd.ParseFlags([]string{"--" + flags.FlagPage, "3", "--" + flags.FlagCountTotal}))
			pageReq, err = readPageRequest(cmd)
			require.NoError(t, err)
			require.EqualValues(t, 2*queryPageSize, pageReq.Offset)
			require.True(t, pageReq.CountTotal)

			// a limit above the server's page size does not make --page skip records
			cmd = newCmd()
			require.NoError(t, cmd.ParseFlags([]string{"--" + flags.FlagLimit, "50", "--" + flags.FlagPage, "2"}))
			pageReq, err = readPageRequest(cmd)
			require.NoError(t, err)
			require.EqualValues(t, queryPageSize, pageReq.Limit)
			require.EqualValues(t, queryPageSize, pageReq.Offset)

			// limit 0 means the server's page size
			cmd = newCmd()
			require.NoError(t, cmd.ParseFlags([]string{"--" + flags.FlagLimit, "0", "--" + flags.FlagPage, "3"}))
			pageReq, err = readPageRequest(cmd)
			require.NoError(t, err)
			require.EqualValues(t, queryPageSize, pageReq.Limit)
			require.EqualValues(t, 2*queryPageSize, pageReq.Offset)

			// a smaller limit is kept
			cmd = newCmd()
			require.NoError(t, cmd.ParseFlags([]string{"--" + flags.FlagLimit, "4", "--" + flags.FlagPage, "3"}))
			pageReq, err = readPageRequest(cmd)
			require.NoError(t, err)
			require.EqualValues(t, 4, pageReq.Limit)
			require.EqualValues(t, 8, pageReq.Offset)

			cmd = newCmd()
			require.NoError(t, cmd.ParseFlags([]string{"--" + flags.FlagPageKey, "not base64!"}))
			_, err = readPageRequest(cmd)
			require.Error(t, err)
		})
	}
}

// Every query of the service has a command.
func TestQueryCmd_CoversTheQueryService(t *testing.T) {
	commandOf := map[string]string{
		"ResolveName":              "resolve",
		"ReverseResolve":           "reverse-resolve",
		"GetProfile":               "profile",
		"GetDNSRecords":            "dns-records",
		"GetTLD":                   "tld",
		"ListTLDs":                 "tlds",
		"GetNamesByOwner":          "names-by-owner",
		"Params":                   "params",
		"GetRegistrationFee":       "registration-fee",
		"ListAllNames":             "all-names",
		"GetStats":                 "stats",
		"GetLinkedIdentities":      "identities",
		"QueryStateDigest":         "state-digest",
		"QueryAttestations":        "attestations",
		"QueryStateSnapshot":       "state-snapshot",
		"ResolveWithProof":         "resolve-with-proof",
		"ReverseResolveByIdentity": "reverse-identity",
		"RlnRoster":                "rln-roster",
	}
	commands := subCommands(NewQueryCmd())
	service := reflect.TypeOf((*types.QueryServer)(nil)).Elem()
	for i := 0; i < service.NumMethod(); i++ {
		method := service.Method(i).Name
		name, ok := commandOf[method]
		require.True(t, ok, "query %s has no command in this table", method)
		require.Contains(t, commands, name, "query %s", method)
	}
	require.Len(t, commands, service.NumMethod())
}
