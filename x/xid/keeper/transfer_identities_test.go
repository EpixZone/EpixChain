package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// eventValues returns one attribute of every event of a type, in order.
func eventValues(ctx sdk.Context, eventType, attribute string) []string {
	var out []string
	for _, event := range ctx.EventManager().Events() {
		if event.Type != eventType {
			continue
		}
		for _, attr := range event.Attributes {
			if attr.Key == attribute {
				out = append(out, attr.Value)
			}
		}
	}
	return out
}

// A linked identity is a key of the name's owner that may sign content as the
// name. A transfer used to leave the previous owner's identities active: the
// seller's keys kept signing for the buyer's name and kept their place in the
// RLN roster, and the seller could no longer unlink them. A transfer now
// revokes them, the same way an unlink does.
func TestTransferName_RevokesThePreviousOwnersIdentities(t *testing.T) {
	ctx, k, alice := newTreeResetKeeper(t, "alice", "alice2")
	bob := sdk.AccAddress([]byte("bob_________________"))
	ctx = ctx.WithBlockHeight(100)

	link := func(owner sdk.AccAddress, name string, identity types.LinkedIdentity) error {
		_, err := k.LinkIdentity(ctx, xidtestutil.SignLinkForTest(ctx.ChainID(), &types.MsgLinkIdentity{Owner: owner.String(), Name: name, Tld: "epix", Identity: identity}))
		return err
	}
	laptop, phone, old := xidtestutil.TestIdentityAddress("alicelaptop"), xidtestutil.TestIdentityAddress("alicephone"), xidtestutil.TestIdentityAddress("aliceoldkey")
	require.NoError(t, link(alice, "alice", types.LinkedIdentity{Address: laptop, Label: "laptop", RlnCommitment: commitment("7")}))
	require.NoError(t, link(alice, "alice", types.LinkedIdentity{Address: phone, Label: "phone"}))
	require.NoError(t, link(alice, "alice", types.LinkedIdentity{Address: old, Label: "old"}))
	_, err := k.UnlinkIdentity(ctx.WithBlockHeight(120), &types.MsgUnlinkIdentity{Owner: alice.String(), Name: "alice", Tld: "epix", Address: old})
	require.NoError(t, err)
	_, err = k.UpdateProfile(ctx, &types.MsgUpdateProfile{Owner: alice.String(), Name: "alice", Tld: "epix", Profile: types.Profile{Bio: "about alice"}})
	require.NoError(t, err)
	_, err = k.SetDNSRecord(ctx, &types.MsgSetDNSRecord{Owner: alice.String(), Name: "alice", Tld: "epix", Record: types.DNSRecord{RecordType: types.DNSRecordTypeA, Value: "203.0.113.7", Ttl: 300}})
	require.NoError(t, err)
	rootBefore, found := k.GetContentRoot(ctx, "epix", "alice")
	require.True(t, found)
	require.NotEmpty(t, rootBefore.Root)

	// Alice transfers the name to Bob.
	transferTime := time.Unix(1786934336, 0)
	ctx = ctx.WithBlockHeight(200).WithBlockTime(transferTime).WithEventManager(sdk.NewEventManager())
	_, err = k.TransferName(ctx, &types.MsgTransferName{Owner: alice.String(), NewOwner: bob.String(), Name: "alice", Tld: "epix"})
	require.NoError(t, err)

	// Both active identities are revoked at the transfer height, and the
	// commitment has left the record and the roster.
	for _, address := range []string{laptop, phone} {
		identity, found := k.GetLinkedIdentityEntry(ctx, "epix", "alice", address)
		require.True(t, found, address)
		require.False(t, identity.Active, address)
		require.Equal(t, uint64(200), identity.RevokedAt)
		require.Equal(t, transferTime.Unix(), identity.RevokedAtTime)
		require.Equal(t, uint64(100), identity.AddedAt)
		require.Empty(t, identity.RlnCommitment)
	}
	roster, err := k.RlnRoster(ctx, &types.QueryRlnRosterRequest{})
	require.NoError(t, err)
	require.Empty(t, roster.Entries)

	// The identity that was already revoked keeps its own revocation height.
	identity, found := k.GetLinkedIdentityEntry(ctx, "epix", "alice", old)
	require.True(t, found)
	require.Equal(t, uint64(120), identity.RevokedAt)

	// No active identity is left, so the content root is empty, and the leaf
	// and the digest match the new state.
	rootAfter, found := k.GetContentRoot(ctx, "epix", "alice")
	require.True(t, found)
	require.Empty(t, rootAfter.Root)
	require.Equal(t, uint64(200), rootAfter.UpdatedAt)
	requireProvable(t, ctx, k, "alice")
	res, err := k.ResolveWithProof(ctx, &types.QueryResolveWithProofRequest{Name: "alice", Tld: "epix"})
	require.NoError(t, err)
	require.Equal(t, bob.String(), res.Domain.Record.Owner)
	require.Empty(t, res.Domain.ContentRoot)
	for _, id := range res.Domain.Identities {
		require.False(t, id.Active)
	}

	// The transfer reports what an unlink of each identity reports.
	require.ElementsMatch(t, []string{laptop, phone}, eventValues(ctx, "xid_identity_unlinked", "address"))
	require.Equal(t, []string{""}, eventValues(ctx, "xid_content_root_updated", "root"))
	require.Equal(t, []string{bob.String()}, eventValues(ctx, "xid_name_transferred", "to"))

	// The profile and DNS records travel with the name.
	profile, found := k.GetProfileRecord(ctx, "epix", "alice")
	require.True(t, found)
	require.Equal(t, "about alice", profile.Bio)
	_, found = k.GetDNSRecordEntry(ctx, "epix", "alice", types.DNSRecordTypeA)
	require.True(t, found)

	// Alice can use her RLN commitment again on a name she still owns. Her
	// old keys stay bound to the transferred name.
	require.NoError(t, link(alice, "alice2", types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("alicenewkey"), Label: "laptop", RlnCommitment: commitment("7")}))
	require.ErrorIs(t, link(alice, "alice2", types.LinkedIdentity{Address: laptop, Label: "laptop"}), types.ErrIdentityAlreadyLinked)

	// Bob, the owner now, decides about the records: remove one, link one again.
	_, err = k.RemoveIdentity(ctx, &types.MsgRemoveIdentity{Owner: bob.String(), Name: "alice", Tld: "epix", Address: phone})
	require.NoError(t, err)
	require.NoError(t, link(bob, "alice", types.LinkedIdentity{Address: laptop, Label: "bought with the name"}))
	identity, found = k.GetLinkedIdentityEntry(ctx, "epix", "alice", laptop)
	require.True(t, found)
	require.True(t, identity.Active)
	requireProvable(t, ctx, k, "alice")
}

// A name without active identities transfers as before: no identity events
// and no content root write.
func TestTransferName_WithoutActiveIdentities(t *testing.T) {
	ctx, k, alice := newTreeResetKeeper(t, "alice")
	bob := sdk.AccAddress([]byte("bob_________________"))

	ctx = ctx.WithEventManager(sdk.NewEventManager())
	_, err := k.TransferName(ctx, &types.MsgTransferName{Owner: alice.String(), NewOwner: bob.String(), Name: "alice", Tld: "epix"})
	require.NoError(t, err)

	require.Empty(t, eventValues(ctx, "xid_identity_unlinked", "address"))
	require.Empty(t, eventValues(ctx, "xid_content_root_updated", "root"))
	_, found := k.GetContentRoot(ctx, "epix", "alice")
	require.False(t, found)
	requireProvable(t, ctx, k, "alice")
}
