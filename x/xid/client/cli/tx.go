package cli

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/cosmos/evm/x/xid/types"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/client/tx"
)

// NewTxCmd returns the xid module's root tx command
func NewTxCmd() *cobra.Command {
	txCmd := &cobra.Command{
		Use:                        types.ModuleName,
		Short:                      "xID identity and DNS transaction subcommands",
		DisableFlagParsing:         true,
		SuggestionsMinimumDistance: 2,
		RunE:                       client.ValidateCmd,
	}

	txCmd.AddCommand(
		NewCommitNameCmd(),
		NewRegisterNameCmd(),
		NewTransferNameCmd(),
		NewUpdateProfileCmd(),
		NewSetDNSRecordCmd(),
		NewDeleteDNSRecordCmd(),
		NewLinkIdentityCmd(),
		NewUnlinkIdentityCmd(),
		NewRemoveIdentityCmd(),
		NewSetRlnCommitmentCmd(),
		NewSetPrimaryNameCmd(),
	)
	return txCmd
}

// FlagRlnCommitment is the link-identity flag that carries the identity's RLN
// commitment.
const FlagRlnCommitment = "rln-commitment"

// FlagIdentitySignature is the link-identity flag that carries the identity's
// signature over the link statement.
const FlagIdentitySignature = "identity-signature"

// NewLinkIdentityCmd returns the command for linking (authorizing) an identity
// address to a name — e.g. a device/linked-identity for channel delivery.
func NewLinkIdentityCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "link-identity [name] [tld] [address] [label]",
		Short: "Link an identity address to a name (e.g., link-identity alice epix epix1... phone)",
		Long: `Link an identity address to a name, or link it again to change its label or
to re-activate it after an unlink.

A link replaces the whole identity record. Linking an address that is already
linked without --rln-commitment clears the RLN commitment it holds, which
takes the identity out of the RLN roster, and another identity can then take
that commitment. Pass --rln-commitment again to keep it, or use
set-rln-commitment to change only the commitment.

--identity-signature is required, except to re-link an identity that is
active on the name (to change its label or RLN commitment): the identity's
key must sign the link statement below, in the Bitcoin signed message format
EpixNet uses, and the base64 signature it returns goes in the flag. Name and TLD are in lowercase,
owner is the --from account address:

  EpixChain xID identity link
  chain: <chain-id>
  name: <name>.<tld>
  owner: <owner address>
  identity: <identity address>`,
		Args: cobra.RangeArgs(3, 4),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}

			label := ""
			if len(args) == 4 {
				label = args[3]
			}
			rlnCommitment, err := cmd.Flags().GetString(FlagRlnCommitment)
			if err != nil {
				return err
			}
			sigB64, err := cmd.Flags().GetString(FlagIdentitySignature)
			if err != nil {
				return err
			}
			signature, err := base64.StdEncoding.DecodeString(sigB64)
			if err != nil {
				return fmt.Errorf("--%s must be base64: %w", FlagIdentitySignature, err)
			}

			msg := &types.MsgLinkIdentity{
				Owner: clientCtx.GetFromAddress().String(),
				Name:  types.NormalizeName(args[0]),
				Tld:   types.NormalizeTLD(args[1]),
				Identity: types.LinkedIdentity{
					Address:       args[2],
					Label:         label,
					RlnCommitment: rlnCommitment,
				},
				IdentitySignature: signature,
			}

			if err := msg.ValidateBasic(); err != nil {
				return err
			}

			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}

	cmd.Flags().String(FlagRlnCommitment, "", "RLN commitment of the identity: 64 lowercase hex characters. Without it a re-link clears the commitment the identity holds")
	cmd.Flags().String(FlagIdentitySignature, "", "Base64 signature of the link statement by the identity's key (required unless the identity is active on the name)")
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// NewSetRlnCommitmentCmd returns the command for setting or clearing the RLN
// commitment of an identity that is already linked.
func NewSetRlnCommitmentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set-rln-commitment [name] [tld] [address] [commitment]",
		Short: "Set the RLN commitment of an active linked identity, or clear it with \"\"",
		Long: `Set the RLN commitment of an identity that is linked to a name and active.
The label and the rest of the record are kept. The commitment is 64 lowercase
hex characters: the 32-byte little-endian encoding of a nonzero BN254 scalar
field element. A commitment belongs to one identity at a time.

Leave the commitment out, or pass "", to clear it. The identity then leaves
the RLN roster.`,
		Args: cobra.RangeArgs(3, 4),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}

			commitment := ""
			if len(args) == 4 {
				commitment = args[3]
			}

			msg := &types.MsgSetRlnCommitment{
				Owner:      clientCtx.GetFromAddress().String(),
				Name:       args[0],
				Tld:        args[1],
				Address:    args[2],
				Commitment: commitment,
			}

			if err := msg.ValidateBasic(); err != nil {
				return err
			}

			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}

	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// NewUnlinkIdentityCmd returns the command for revoking a linked identity from a name.
func NewUnlinkIdentityCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "unlink-identity [name] [tld] [address]",
		Short: "Revoke a linked identity from a name (e.g., unlink-identity alice epix epix1...)",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}

			msg := &types.MsgUnlinkIdentity{
				Owner:   clientCtx.GetFromAddress().String(),
				Name:    args[0],
				Tld:     args[1],
				Address: args[2],
			}

			if err := msg.ValidateBasic(); err != nil {
				return err
			}

			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}

	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// NewRemoveIdentityCmd returns the command for removing a revoked linked
// identity from a name, which frees its record slot.
func NewRemoveIdentityCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove-identity [name] [tld] [address]",
		Short: "Remove a revoked linked identity from a name to free its slot (e.g., remove-identity alice epix epix1...)",
		Long: `Remove a revoked (unlinked) identity record from a name. This frees one of the
name's identity record slots. Unlink the identity first if it is still active.
The address stays bound to this name: it can be linked to this name again, but
never to another one.`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}

			msg := &types.MsgRemoveIdentity{
				Owner:   clientCtx.GetFromAddress().String(),
				Name:    args[0],
				Tld:     args[1],
				Address: args[2],
			}

			if err := msg.ValidateBasic(); err != nil {
				return err
			}

			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}

	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// NewSetPrimaryNameCmd returns the command for choosing the sender's primary name
func NewSetPrimaryNameCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set-primary-name [name] [tld]",
		Short: "Make a name you own the one your address resolves to (e.g., set-primary-name alice epix)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}

			msg := &types.MsgSetPrimaryName{
				Owner: clientCtx.GetFromAddress().String(),
				Name:  args[0],
				Tld:   args[1],
			}

			if err := msg.ValidateBasic(); err != nil {
				return err
			}

			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}

	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// parseNameCommitSecret decodes the 32-byte secret of a name commitment from
// 64 hex characters.
func parseNameCommitSecret(arg string) ([]byte, error) {
	secret, err := hex.DecodeString(arg)
	if err != nil || len(secret) != types.NameCommitLength {
		return nil, fmt.Errorf("secret must be %d hex characters (for example from: openssl rand -hex 32)", 2*types.NameCommitLength)
	}
	return secret, nil
}

// NewCommitNameCmd returns the command for committing to a name registration
func NewCommitNameCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "commit-name [name] [tld] [secret]",
		Short: "Commit to registering a name, the first of the two registration steps",
		Long: `Commit to registering a name without revealing it. The secret is 32 random
bytes as 64 hex characters (for example from: openssl rand -hex 32); keep it.
From the next block on, and for 14400 blocks, register the name with the
same secret from the same account:

  epixd tx xid commit-name alice epix <secret> --from me
  epixd tx xid register alice epix <secret> --from me`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			secret, err := parseNameCommitSecret(args[2])
			if err != nil {
				return err
			}

			owner := clientCtx.GetFromAddress()
			name, tld := types.NormalizeName(args[0]), types.NormalizeTLD(args[1])
			if err := types.ValidateName(name); err != nil {
				return err
			}
			if err := types.ValidateTLD(tld); err != nil {
				return err
			}

			msg := &types.MsgCommitName{
				Owner:      owner.String(),
				Commitment: types.ComputeNameCommitment(name, tld, owner.Bytes(), secret),
			}

			if err := msg.ValidateBasic(); err != nil {
				return err
			}

			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}

	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// NewRegisterNameCmd returns the command for registering a name
func NewRegisterNameCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "register [name] [tld] [secret]",
		Short: "Register a name under a TLD, revealing the secret of an earlier commit-name",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			secret, err := parseNameCommitSecret(args[2])
			if err != nil {
				return err
			}

			msg := &types.MsgRegisterName{
				Owner:  clientCtx.GetFromAddress().String(),
				Name:   types.NormalizeName(args[0]),
				Tld:    types.NormalizeTLD(args[1]),
				Secret: secret,
			}

			if err := msg.ValidateBasic(); err != nil {
				return err
			}

			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}

	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// NewTransferNameCmd returns the command for transferring a name
func NewTransferNameCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "transfer [name] [tld] [new-owner]",
		Short: "Transfer ownership of a name to a new address",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}

			msg := &types.MsgTransferName{
				Owner:    clientCtx.GetFromAddress().String(),
				Name:     args[0],
				Tld:      args[1],
				NewOwner: args[2],
			}

			if err := msg.ValidateBasic(); err != nil {
				return err
			}

			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}

	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// NewUpdateProfileCmd returns the command for updating a profile
func NewUpdateProfileCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update-profile [name] [tld] [avatar-url] [bio]",
		Short: "Update the profile for a name",
		Args:  cobra.ExactArgs(4),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}

			msg := &types.MsgUpdateProfile{
				Owner: clientCtx.GetFromAddress().String(),
				Name:  args[0],
				Tld:   args[1],
				Profile: types.Profile{
					Avatar: args[2],
					Bio:    args[3],
				},
			}

			if err := msg.ValidateBasic(); err != nil {
				return err
			}

			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}

	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// dnsRecordTypesHelp lists the DNS record types a name can hold.
const dnsRecordTypesHelp = `  1      A
  2      NS
  5      CNAME
  15     MX
  16     TXT
  28     AAAA
  33     SRV
  65280  EpixNet (linked identity discovery)`

// NewSetDNSRecordCmd returns the command for setting a DNS record
func NewSetDNSRecordCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set-dns [name] [tld] [record-type] [value] [ttl]",
		Short: "Set a DNS record for a name (record-type is the IANA number, e.g. 1=A, 28=AAAA)",
		Long: `Set a DNS record for a name. A name holds one record per type, so setting a
type again replaces its record.

record-type is the IANA number of the type. The supported types are:
` + dnsRecordTypesHelp + `

The value is stored as given and is not checked against the type. ttl is in
seconds, 0 or between ` + fmt.Sprint(types.MinDNSTTL) + ` and ` + fmt.Sprint(types.MaxDNSTTL) + `.`,
		Args: cobra.ExactArgs(5),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}

			var recordType uint32
			if _, err := fmt.Sscan(args[2], &recordType); err != nil {
				return fmt.Errorf("invalid record type: %s", args[2])
			}

			var ttl uint32
			if _, err := fmt.Sscan(args[4], &ttl); err != nil {
				return fmt.Errorf("invalid TTL: %s", args[4])
			}

			msg := &types.MsgSetDNSRecord{
				Owner: clientCtx.GetFromAddress().String(),
				Name:  args[0],
				Tld:   args[1],
				Record: types.DNSRecord{
					RecordType: recordType,
					Value:      args[3],
					Ttl:        ttl,
				},
			}

			if err := msg.ValidateBasic(); err != nil {
				return err
			}

			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}

	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// NewDeleteDNSRecordCmd returns the command for deleting a DNS record
func NewDeleteDNSRecordCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete-dns [name] [tld] [record-type]",
		Short: "Delete a DNS record from a name (record-type is the IANA number, e.g. 1=A, 28=AAAA)",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}

			var recordType uint32
			if _, err := fmt.Sscan(args[2], &recordType); err != nil {
				return fmt.Errorf("invalid record type: %s", args[2])
			}

			msg := &types.MsgDeleteDNSRecord{
				Owner:      clientCtx.GetFromAddress().String(),
				Name:       args[0],
				Tld:        args[1],
				RecordType: recordType,
			}

			if err := msg.ValidateBasic(); err != nil {
				return err
			}

			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}

	flags.AddTxFlagsToCmd(cmd)
	return cmd
}
