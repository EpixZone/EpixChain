package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/xid/types"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/crypto/keyring"
	clitestutil "github.com/cosmos/cosmos-sdk/testutil/cli"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
)

// generatedMsg runs a tx command with --generate-only, which needs no node
// and no key, and returns the one message of the unsigned tx as JSON fields.
func generatedMsg(t *testing.T, cmd *cobra.Command, from sdk.AccAddress, args ...string) (map[string]interface{}, error) {
	t.Helper()
	encCfg := moduletestutil.MakeTestEncodingConfig()
	types.RegisterInterfaces(encCfg.InterfaceRegistry)
	clientCtx := client.Context{}.
		WithCodec(encCfg.Codec).
		WithTxConfig(encCfg.TxConfig).
		WithInterfaceRegistry(encCfg.InterfaceRegistry).
		WithKeyring(keyring.NewInMemory(encCfg.Codec)).
		WithChainID("test-1")

	args = append(args, "--"+flags.FlagFrom, from.String(), "--"+flags.FlagGenerateOnly)
	out, err := clitestutil.ExecTestCLICmd(clientCtx, cmd, args)
	if err != nil {
		return nil, err
	}
	var tx struct {
		Body struct {
			Messages []map[string]interface{} `json:"messages"`
		} `json:"body"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &tx), out.String())
	require.Len(t, tx.Body.Messages, 1)
	return tx.Body.Messages[0], nil
}

var testOwner = sdk.AccAddress([]byte("owner_______________"))

// testSignature is a 65-byte signature in base64. The CLI only decodes it;
// the chain checks it.
var testSignature = base64.StdEncoding.EncodeToString(append([]byte{27}, bytes.Repeat([]byte{1}, 64)...))

// link-identity can carry an RLN commitment, and its help says what a
// re-link without one does.
func TestLinkIdentityCmd_RlnCommitment(t *testing.T) {
	commitment := strings.Repeat("0", 63) + "7"

	msg, err := generatedMsg(t, NewLinkIdentityCmd(), testOwner, "alice", "epix", "epix1device", "phone", "--"+FlagRlnCommitment, commitment, "--"+FlagIdentitySignature, testSignature)
	require.NoError(t, err)
	require.Equal(t, "/xid.v1.MsgLinkIdentity", msg["@type"])
	require.Equal(t, testOwner.String(), msg["owner"])
	identity := msg["identity"].(map[string]interface{})
	require.Equal(t, "epix1device", identity["address"])
	require.Equal(t, "phone", identity["label"])
	require.Equal(t, commitment, identity["rln_commitment"])
	require.Equal(t, testSignature, msg["identity_signature"])

	// without the flag the message carries no commitment
	msg, err = generatedMsg(t, NewLinkIdentityCmd(), testOwner, "alice", "epix", "epix1device", "phone", "--"+FlagIdentitySignature, testSignature)
	require.NoError(t, err)
	identity = msg["identity"].(map[string]interface{})
	require.Equal(t, "", identity["rln_commitment"])

	// a commitment in the wrong format is refused before anything is sent
	_, err = generatedMsg(t, NewLinkIdentityCmd(), testOwner, "alice", "epix", "epix1device", "phone", "--"+FlagRlnCommitment, "abc", "--"+FlagIdentitySignature, testSignature)
	require.ErrorIs(t, err, types.ErrInvalidRlnCommitment)

	// without a signature (an active identity's re-link) none is sent; a
	// signature that does not decode stops the command
	msg, err = generatedMsg(t, NewLinkIdentityCmd(), testOwner, "alice", "epix", "epix1device", "phone")
	require.NoError(t, err)
	require.Nil(t, msg["identity_signature"])
	_, err = generatedMsg(t, NewLinkIdentityCmd(), testOwner, "alice", "epix", "epix1device", "phone", "--"+FlagIdentitySignature, "%%%")
	require.ErrorContains(t, err, "must be base64")

	cmd := NewLinkIdentityCmd()
	require.Contains(t, cmd.Long, "clears the RLN commitment")
	require.Contains(t, cmd.Flags().Lookup(FlagRlnCommitment).Usage, "clears the commitment")
}

// set-rln-commitment sends MsgSetRlnCommitment, with an empty commitment to
// clear it.
func TestSetRlnCommitmentCmd(t *testing.T) {
	var found bool
	for _, sub := range NewTxCmd().Commands() {
		found = found || sub.Name() == "set-rln-commitment"
	}
	require.True(t, found, "set-rln-commitment is a tx subcommand")

	commitment := strings.Repeat("0", 63) + "7"
	msg, err := generatedMsg(t, NewSetRlnCommitmentCmd(), testOwner, "alice", "epix", "epix1device", commitment)
	require.NoError(t, err)
	require.Equal(t, "/xid.v1.MsgSetRlnCommitment", msg["@type"])
	require.Equal(t, testOwner.String(), msg["owner"])
	require.Equal(t, "alice", msg["name"])
	require.Equal(t, "epix", msg["tld"])
	require.Equal(t, "epix1device", msg["address"])
	require.Equal(t, commitment, msg["commitment"])

	for _, args := range [][]string{
		{"alice", "epix", "epix1device"},
		{"alice", "epix", "epix1device", ""},
	} {
		msg, err = generatedMsg(t, NewSetRlnCommitmentCmd(), testOwner, args...)
		require.NoError(t, err)
		require.Equal(t, "", msg["commitment"])
	}

	_, err = generatedMsg(t, NewSetRlnCommitmentCmd(), testOwner, "alice", "epix", "epix1device", "abc")
	require.ErrorIs(t, err, types.ErrInvalidRlnCommitment)
}

// Every message a name owner can send has a command. The rest are listed
// with the reason they have none.
func TestTxCmd_CoversTheOwnerMessages(t *testing.T) {
	commandOf := map[string]string{
		"CommitName":       "commit-name",
		"RegisterName":     "register",
		"TransferName":     "transfer",
		"UpdateProfile":    "update-profile",
		"SetDNSRecord":     "set-dns",
		"DeleteDNSRecord":  "delete-dns",
		"LinkIdentity":     "link-identity",
		"UnlinkIdentity":   "unlink-identity",
		"RemoveIdentity":   "remove-identity",
		"SetRlnCommitment": "set-rln-commitment",
		"SetPrimaryName":   "set-primary-name",
	}
	noCommand := map[string]string{
		"CreateTLD":         "governance only",
		"UpdateTLDConfig":   "governance only",
		"UpdateParams":      "governance only",
		"UpdateContentRoot": "deprecated, the handler always refuses it",
		"AttestStateDigest": "validators attest through vote extensions",
	}
	commands := subCommands(NewTxCmd())
	service := reflect.TypeOf((*types.MsgServer)(nil)).Elem()
	for i := 0; i < service.NumMethod(); i++ {
		method := service.Method(i).Name
		if _, skipped := noCommand[method]; skipped {
			continue
		}
		name, ok := commandOf[method]
		require.True(t, ok, "message %s has no command in this table", method)
		require.Contains(t, commands, name, "message %s", method)
	}
	require.Len(t, commands, len(commandOf))
}

func TestSetPrimaryNameCmd(t *testing.T) {
	msg, err := generatedMsg(t, NewSetPrimaryNameCmd(), testOwner, "alice", "epix")
	require.NoError(t, err)
	require.Equal(t, "/xid.v1.MsgSetPrimaryName", msg["@type"])
	require.Equal(t, testOwner.String(), msg["owner"])
	require.Equal(t, "alice", msg["name"])
	require.Equal(t, "epix", msg["tld"])

	_, err = generatedMsg(t, NewSetPrimaryNameCmd(), testOwner, "bad name", "epix")
	require.ErrorIs(t, err, types.ErrInvalidName)
}

// The set-dns help lists every record type the chain accepts, by number.
func TestSetDNSRecordCmd_HelpListsTheSupportedTypes(t *testing.T) {
	names := map[uint32]string{
		types.DNSRecordTypeA:       "A",
		types.DNSRecordTypeNS:      "NS",
		types.DNSRecordTypeCNAME:   "CNAME",
		types.DNSRecordTypeMX:      "MX",
		types.DNSRecordTypeTXT:     "TXT",
		types.DNSRecordTypeAAAA:    "AAAA",
		types.DNSRecordTypeSRV:     "SRV",
		types.DNSRecordTypeEpixNet: "EpixNet",
	}
	help := NewSetDNSRecordCmd().Long
	listed := 0
	for _, line := range strings.Split(help, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		number, err := strconv.ParseUint(fields[0], 10, 32)
		if err != nil {
			continue
		}
		require.NoError(t, types.ValidateDNSRecordType(uint32(number)), line)
		require.Equal(t, names[uint32(number)], fields[1], line)
		listed++
	}
	require.Equal(t, len(names), listed)

	// 28 is AAAA and 2 is NS, in the one-line help too
	require.Contains(t, NewSetDNSRecordCmd().Short, "28=AAAA")
	require.Contains(t, NewDeleteDNSRecordCmd().Short, "28=AAAA")
}

// commit-name sends the commitment of (name, tld, owner, secret), and
// register reveals the same secret.
func TestCommitNameAndRegisterCmds(t *testing.T) {
	secret := strings.Repeat("ab", 32)
	secretBytes, err := hex.DecodeString(secret)
	require.NoError(t, err)

	msg, err := generatedMsg(t, NewCommitNameCmd(), testOwner, "Alice", "EPIX", secret)
	require.NoError(t, err)
	require.Equal(t, "/xid.v1.MsgCommitName", msg["@type"])
	require.Equal(t, testOwner.String(), msg["owner"])
	want := types.ComputeNameCommitment("alice", "epix", testOwner.Bytes(), secretBytes)
	require.Equal(t, base64.StdEncoding.EncodeToString(want), msg["commitment"])

	msg, err = generatedMsg(t, NewRegisterNameCmd(), testOwner, "Alice", "EPIX", secret)
	require.NoError(t, err)
	require.Equal(t, "/xid.v1.MsgRegisterName", msg["@type"])
	require.Equal(t, "alice", msg["name"])
	require.Equal(t, "epix", msg["tld"])
	require.Equal(t, base64.StdEncoding.EncodeToString(secretBytes), msg["secret"])

	for _, bad := range []string{"abc", strings.Repeat("ab", 31), strings.Repeat("zz", 32)} {
		_, err = generatedMsg(t, NewCommitNameCmd(), testOwner, "alice", "epix", bad)
		require.ErrorContains(t, err, "secret must be 64 hex characters")
		_, err = generatedMsg(t, NewRegisterNameCmd(), testOwner, "alice", "epix", bad)
		require.ErrorContains(t, err, "secret must be 64 hex characters")
	}
}
