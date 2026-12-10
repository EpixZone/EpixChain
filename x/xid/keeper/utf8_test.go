package keeper_test

import (
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// Records are stored as JSON, which replaces a byte that is not valid UTF-8
// with U+FFFD. An identity address with such a byte used to be stored under
// the key of the raw address while the record held the rewritten one: the
// address the chain reported no longer led to the record, and two different
// raw addresses on two names were stored as the same string, which a genesis
// import then refused. Such strings are now refused before anything is
// written.
func TestLinkIdentity_RefusesInvalidUTF8(t *testing.T) {
	ctx, k, owner := newTreeResetKeeper(t, "alice", "bobby")

	for name, identity := range map[string]types.LinkedIdentity{
		"alice": {Address: "epix1x\xff", Label: "device"},
		"bobby": {Address: xidtestutil.TestIdentityAddress("ok"), Label: "dev\xfeice"},
	} {
		msg := &types.MsgLinkIdentity{Owner: owner.String(), Name: name, Tld: "epix", Identity: identity}
		require.ErrorIs(t, msg.ValidateBasic(), types.ErrInvalidIdentity)

		// The keeper refuses it too, for callers that skip ValidateBasic.
		_, err := k.LinkIdentity(ctx, xidtestutil.SignLinkForTest(ctx.ChainID(), msg))
		require.ErrorIs(t, err, types.ErrInvalidIdentity)
		require.Empty(t, k.GetAllLinkedIdentities(ctx, "epix", name))
	}
	_, _, found := k.GetLinkedIdentityOwner(ctx, "epix1x\xff")
	require.False(t, found)

	// Multi-byte UTF-8 is still fine.
	msg := &types.MsgLinkIdentity{
		Owner: owner.String(), Name: "alice", Tld: "epix",
		Identity: types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("ok"), Label: "téléphone 📱"},
	}
	xidtestutil.SignLinkForTest(ctx.ChainID(), msg)
	require.NoError(t, msg.ValidateBasic())
	_, err := k.LinkIdentity(ctx, msg)
	require.NoError(t, err)
	stored, found := k.GetLinkedIdentityEntry(ctx, "epix", "alice", xidtestutil.TestIdentityAddress("ok"))
	require.True(t, found)
	require.Equal(t, "téléphone 📱", stored.Label)
}

// The other free-text fields that are stored as JSON have the same rule, so
// what is stored is always exactly what was sent.
func TestProfileAndDNS_RefuseInvalidUTF8(t *testing.T) {
	owner := sdk.AccAddress([]byte("owner_______________")).String()

	for label, profile := range map[string]types.Profile{
		"avatar":         {Avatar: "ipfs://\xff"},
		"bio":            {Bio: "hi\xc0"},
		"metadata key":   {Metadata: []types.KeyValue{{Key: "k\xff", Value: "v"}}},
		"metadata value": {Metadata: []types.KeyValue{{Key: "k", Value: "v\xff"}}},
	} {
		msg := &types.MsgUpdateProfile{Owner: owner, Name: "alice", Tld: "epix", Profile: profile}
		require.ErrorIs(t, msg.ValidateBasic(), types.ErrInvalidProfile, label)
	}
	ok := &types.MsgUpdateProfile{Owner: owner, Name: "alice", Tld: "epix", Profile: types.Profile{
		Avatar: "ipfs://ок", Bio: "こんにちは", Metadata: []types.KeyValue{{Key: "ключ", Value: "значение"}},
	}}
	require.NoError(t, ok.ValidateBasic())

	dns := &types.MsgSetDNSRecord{Owner: owner, Name: "alice", Tld: "epix", Record: types.DNSRecord{
		RecordType: types.DNSRecordTypeTXT, Value: "v=\xff", Ttl: 300,
	}}
	require.ErrorIs(t, dns.ValidateBasic(), types.ErrInvalidDNSRecord)
	dns.Record.Value = "v=ünï"
	require.NoError(t, dns.ValidateBasic())
}

// A record linked on v0.7.5 with an address that is not valid UTF-8 is
// stored under the key of the raw bytes, with the address rewritten by the
// JSON encoder. An unlink or remove names it by the raw bytes, which a
// message nested in another one can carry. The events must carry the stored
// address, which is valid UTF-8.
func TestUnlinkAndRemove_EventsCarryTheStoredAddress(t *testing.T) {
	ctx, k, owner := newTreeResetKeeper(t, "alice")

	// ImportLinkedIdentityEntry writes what the old binary wrote: the same
	// key and the same JSON, with no UTF-8 check.
	const raw = "epix1x\xff"
	require.NoError(t, k.ImportLinkedIdentityEntry(ctx, "epix", "alice", types.LinkedIdentity{Address: raw, Label: "old", Active: true}))
	all := k.GetAllLinkedIdentities(ctx, "epix", "alice")
	require.Len(t, all, 1)
	stored := all[0].Address
	require.True(t, utf8.ValidString(stored))
	require.NotEqual(t, raw, stored)

	ctx = ctx.WithEventManager(sdk.NewEventManager())
	_, err := k.UnlinkIdentity(ctx, &types.MsgUnlinkIdentity{Owner: owner.String(), Name: "alice", Tld: "epix", Address: raw})
	require.NoError(t, err)
	require.Equal(t, []string{stored}, eventValues(ctx, "xid_identity_unlinked", "address"))

	ctx = ctx.WithEventManager(sdk.NewEventManager())
	_, err = k.RemoveIdentity(ctx, &types.MsgRemoveIdentity{Owner: owner.String(), Name: "alice", Tld: "epix", Address: raw})
	require.NoError(t, err)
	require.Equal(t, []string{stored}, eventValues(ctx, "xid_identity_removed", "address"))
}
