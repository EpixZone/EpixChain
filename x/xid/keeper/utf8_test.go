package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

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
		"bobby": {Address: "epix1ok", Label: "dev\xfeice"},
	} {
		msg := &types.MsgLinkIdentity{Owner: owner.String(), Name: name, Tld: "epix", Identity: identity}
		require.ErrorIs(t, msg.ValidateBasic(), types.ErrInvalidIdentity)

		// The keeper refuses it too, for callers that skip ValidateBasic.
		_, err := k.LinkIdentity(ctx, msg)
		require.ErrorIs(t, err, types.ErrInvalidIdentity)
		require.Empty(t, k.GetAllLinkedIdentities(ctx, "epix", name))
	}
	_, _, found := k.GetLinkedIdentityOwner(ctx, "epix1x\xff")
	require.False(t, found)

	// Multi-byte UTF-8 is still fine.
	msg := &types.MsgLinkIdentity{
		Owner: owner.String(), Name: "alice", Tld: "epix",
		Identity: types.LinkedIdentity{Address: "epix1ok", Label: "téléphone 📱"},
	}
	require.NoError(t, msg.ValidateBasic())
	_, err := k.LinkIdentity(ctx, msg)
	require.NoError(t, err)
	stored, found := k.GetLinkedIdentityEntry(ctx, "epix", "alice", "epix1ok")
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
