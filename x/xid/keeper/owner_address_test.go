package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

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
	_, err := k.RegisterName(ctx, msg)
	require.ErrorIs(t, err, errortypes.ErrInvalidAddress)

	require.False(t, k.HasNameRecord(ctx, "epix", "bbb"))
	require.Zero(t, k.GetOwnerCount(ctx, victim))

	msg = &types.MsgRegisterName{Owner: owner.String(), Name: "bbb", Tld: "epix"}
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
