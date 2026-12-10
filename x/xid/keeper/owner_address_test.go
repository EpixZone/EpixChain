package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
)

// A new owner longer than 20 bytes used to be accepted. The owner index, the
// owner count and the primary name are keyed by the first 20 address bytes,
// so the name showed up under the account those bytes spell, which never
// signed anything. Such a transfer is now refused and writes nothing.
func TestTransferName_RefusesNewOwnerThatIsNot20Bytes(t *testing.T) {
	ctx, k, sender := newTreeResetKeeper(t, "aaa")
	victim := sdk.AccAddress([]byte("victim______________"))

	long := sdk.AccAddress(append(append([]byte{}, victim.Bytes()...), sender.Bytes()...))
	short := sdk.AccAddress(victim.Bytes()[:12])

	for _, newOwner := range []sdk.AccAddress{long, short} {
		msg := &types.MsgTransferName{Owner: sender.String(), NewOwner: newOwner.String(), Name: "aaa", Tld: "epix"}
		require.ErrorIs(t, msg.ValidateBasic(), errortypes.ErrInvalidAddress, "%d-byte new owner", len(newOwner))

		// The keeper refuses it too, for callers that skip ValidateBasic.
		_, err := k.TransferName(ctx, msg)
		require.ErrorIs(t, err, errortypes.ErrInvalidAddress, "%d-byte new owner", len(newOwner))
	}

	record, found := k.GetNameRecord(ctx, "epix", "aaa")
	require.True(t, found)
	require.Equal(t, sender.String(), record.Owner)

	require.Zero(t, k.GetOwnerCount(ctx, victim))
	_, _, hasPrimary := k.GetPrimaryNameEntry(ctx, victim)
	require.False(t, hasPrimary)
	require.Empty(t, k.GetNamesByOwnerAddr(ctx, victim))
	res, err := k.ReverseResolve(ctx, &types.QueryReverseResolveRequest{Address: victim.String()})
	require.NoError(t, err)
	require.Nil(t, res.PrimaryName)

	// A 20-byte new owner still works.
	msg := &types.MsgTransferName{Owner: sender.String(), NewOwner: victim.String(), Name: "aaa", Tld: "epix"}
	require.NoError(t, msg.ValidateBasic())
	_, err = k.TransferName(ctx, msg)
	require.NoError(t, err)
	require.Equal(t, uint64(1), k.GetOwnerCount(ctx, victim))
}

// Registration has the same rule: the registrant becomes the owner.
func TestRegisterName_RefusesOwnerThatIsNot20Bytes(t *testing.T) {
	ctx, k, owner := newTreeResetKeeper(t)
	victim := sdk.AccAddress([]byte("victim______________"))
	long := sdk.AccAddress(append(append([]byte{}, victim.Bytes()...), owner.Bytes()[:12]...))

	msg := &types.MsgRegisterName{Owner: long.String(), Name: "bbb", Tld: "epix"}
	require.ErrorIs(t, msg.ValidateBasic(), errortypes.ErrInvalidAddress)
	_, err := k.RegisterName(ctx, xidtestutil.CommitForTest(ctx, k, msg))
	require.ErrorIs(t, err, errortypes.ErrInvalidAddress)

	require.False(t, k.HasNameRecord(ctx, "epix", "bbb"))
	require.Zero(t, k.GetOwnerCount(ctx, victim))

	msg = xidtestutil.CommitForTest(ctx, k, &types.MsgRegisterName{Owner: owner.String(), Name: "bbb", Tld: "epix"})
	require.NoError(t, msg.ValidateBasic())
	_, err = k.RegisterName(ctx, msg)
	require.NoError(t, err)
}

// A name that a longer address already holds can still be transferred away
// by that address, which also takes it out of the 20-byte account's index.
func TestTransferName_LongOwnerCanStillTransferAway(t *testing.T) {
	ctx, k, _ := newTreeResetKeeper(t)
	victim := sdk.AccAddress([]byte("victim______________"))
	long := sdk.AccAddress(append(append([]byte{}, victim.Bytes()...), []byte("extra_bytes_")...))
	rescuer := sdk.AccAddress([]byte("rescuer_____________"))

	// The state an earlier binary could leave behind.
	k.SetNameRecord(ctx, types.NameRecord{Name: "old", Tld: "epix", Owner: long.String()})
	k.SetOwnerIndex(ctx, long, "epix", "old")
	k.IncrementOwnerCount(ctx, long)
	k.SetPrimaryNameEntry(ctx, long, "epix", "old")
	k.UpdateDomainInTree(ctx, "epix", "old")
	require.Equal(t, uint64(1), k.GetOwnerCount(ctx, victim))

	_, err := k.TransferName(ctx, &types.MsgTransferName{Owner: long.String(), NewOwner: rescuer.String(), Name: "old", Tld: "epix"})
	require.NoError(t, err)

	require.Zero(t, k.GetOwnerCount(ctx, victim))
	require.Empty(t, k.GetNamesByOwnerAddr(ctx, victim))
	_, _, hasPrimary := k.GetPrimaryNameEntry(ctx, victim)
	require.False(t, hasPrimary)
	require.Equal(t, uint64(1), k.GetOwnerCount(ctx, rescuer))
}

// The owner index and the primary name are keyed by 20 bytes of the owner:
// a longer address is cut and a shorter one is padded with zeros. A lookup
// for an address of another length used to return the names of the 20-byte
// account that shares those bytes. The lookups now compare the full owner.
func TestOwnerLookups_DoNotMixAddressesOfDifferentLength(t *testing.T) {
	ctx, k, owner := newTreeResetKeeper(t, "alice")
	long := sdk.AccAddress(append(append([]byte{}, owner.Bytes()...), []byte("twelve_bytes")...))
	require.Len(t, long.Bytes(), 32)

	// A 20-byte account whose first 8 bytes are zero, and the 12-byte
	// address that is padded to it.
	padded := sdk.AccAddress(append(make([]byte, 8), []byte("twelve_bytes")...))
	short := sdk.AccAddress([]byte("twelve_bytes"))
	_, err := k.RegisterNameRecord(ctx, padded, "epix", "padded")
	require.NoError(t, err)

	// A name that a longer address holds, which an earlier binary allowed.
	victim := sdk.AccAddress([]byte("victim______________"))
	longOwner := sdk.AccAddress(append(append([]byte{}, victim.Bytes()...), []byte("extra_bytes_")...))
	k.SetNameRecord(ctx, types.NameRecord{Name: "old", Tld: "epix", Owner: longOwner.String()})
	k.SetOwnerIndex(ctx, longOwner, "epix", "old")
	k.IncrementOwnerCount(ctx, longOwner)
	k.SetPrimaryNameEntry(ctx, longOwner, "epix", "old")
	k.UpdateDomainInTree(ctx, "epix", "old")

	// names returns what the three ways to list or resolve an address give.
	// It runs on a cache of the state, as a query does.
	names := func(addr sdk.AccAddress) (list []string, first string, byOwner []string, reverse string) {
		qctx, _ := ctx.CacheContext()
		for _, record := range k.GetNamesByOwnerAddr(qctx, addr) {
			list = append(list, record.Name)
		}
		if record, found := k.GetFirstNameByOwnerAddr(qctx, addr); found {
			first = record.Name
		}
		res, err := k.GetNamesByOwner(qctx, &types.QueryGetNamesByOwnerRequest{Owner: addr.String()})
		require.NoError(t, err)
		for _, record := range res.Names {
			byOwner = append(byOwner, record.Name)
		}
		rev, err := k.ReverseResolve(qctx, &types.QueryReverseResolveRequest{Address: addr.String()})
		require.NoError(t, err)
		if rev.PrimaryName != nil {
			reverse = rev.PrimaryName.Name
		}
		return list, first, byOwner, reverse
	}

	for _, tc := range []struct {
		label string
		addr  sdk.AccAddress
		want  string // the one name the address owns, or "" for none
	}{
		{"the 20-byte owner", owner, "alice"},
		{"a longer address that starts with the owner's bytes", long, ""},
		{"the zero-prefixed 20-byte account", padded, "padded"},
		{"the 12-byte address padded to it", short, ""},
		{"the 20-byte account under a long owner", victim, ""},
		{"the long owner of an old name", longOwner, "old"},
	} {
		list, first, byOwner, reverse := names(tc.addr)
		if tc.want == "" {
			require.Empty(t, list, tc.label)
			require.Empty(t, byOwner, tc.label)
		} else {
			require.Equal(t, []string{tc.want}, list, tc.label)
			require.Equal(t, []string{tc.want}, byOwner, tc.label)
		}
		require.Equal(t, tc.want, first, tc.label)
		require.Equal(t, tc.want, reverse, tc.label)
	}
}
