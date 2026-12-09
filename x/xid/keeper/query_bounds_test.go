package keeper_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/xid/keeper"
	"github.com/cosmos/evm/x/xid/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/query"
)

// keeperWithNames registers n names (name000, name001, ...) for one owner.
func keeperWithNames(t *testing.T, n int) (sdk.Context, keeper.Keeper, sdk.AccAddress) {
	t.Helper()
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("name%03d", i)
	}
	return newTreeResetKeeper(t, names...)
}

// kvGas runs fn on a fresh gas meter and returns the KV gas it used. Every
// store read and iterator step is charged, so this measures the store work
// of a query.
func kvGas(ctx sdk.Context, fn func(ctx sdk.Context)) uint64 {
	ctx = ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
	fn(ctx)
	return ctx.GasMeter().GasConsumed()
}

// With count_total set, QueryStateSnapshot used to walk every name record to
// fill pagination.total. It now reads the stored counter, like ListAllNames,
// so one page costs the same whatever the number of names.
func TestQueryStateSnapshot_CountTotalDoesNotWalkEveryName(t *testing.T) {
	snapshotGas := func(n int) uint64 {
		ctx, k, _ := keeperWithNames(t, n)
		return kvGas(ctx, func(ctx sdk.Context) {
			res, err := k.QueryStateSnapshot(ctx, &types.QueryStateSnapshotRequest{
				Pagination: &query.PageRequest{Limit: 1, CountTotal: true},
			})
			require.NoError(t, err)
			require.Len(t, res.Domains, 1)
			require.Equal(t, "name000", res.Domains[0].Record.Name)
			require.Equal(t, uint64(n), res.Pagination.Total) //nolint:gosec // test
			require.NotEmpty(t, res.Pagination.NextKey)
		})
	}
	require.Equal(t, snapshotGas(10), snapshotGas(40))
}

// RlnRoster has no stored count, so it does not count at all: count_total is
// ignored and one page costs the same whatever the roster size.
func TestRlnRoster_CountTotalDoesNotWalkTheRoster(t *testing.T) {
	rosterGas := func(commitments int) uint64 {
		ctx, k, _ := keeperWithNames(t, 1)
		for i := 1; i <= commitments; i++ {
			// The 32 little-endian bytes of the field element i.
			c := fmt.Sprintf("%02x", i) + strings.Repeat("0", 62)
			require.NoError(t, k.SetLinkedIdentityEntry(ctx, "epix", "name000",
				types.LinkedIdentity{Address: fmt.Sprintf("epix1node%03d", i), RlnCommitment: c}))
		}
		return kvGas(ctx, func(ctx sdk.Context) {
			res, err := k.RlnRoster(ctx, &types.QueryRlnRosterRequest{
				Pagination: &query.PageRequest{Limit: 1, CountTotal: true},
			})
			require.NoError(t, err)
			require.Len(t, res.Entries, 1)
			require.Equal(t, "epix1node001", res.Entries[0].Address)
			require.Zero(t, res.Pagination.Total)
			require.NotEmpty(t, res.Pagination.NextKey)
		})
	}
	require.Equal(t, rosterGas(5), rosterGas(25))
}

// An address with names but no primary name falls back to the first name in
// its owner index. The query used to load every name of the address to
// return that one.
func TestReverseResolve_FallbackReadsOneName(t *testing.T) {
	reverseGas := func(n int) uint64 {
		ctx, k, owner := keeperWithNames(t, n)
		// The state after the address transferred its primary name away.
		k.DeletePrimaryNameEntry(ctx, owner)
		all := k.GetNamesByOwnerAddr(ctx, owner)
		require.Len(t, all, n)

		return kvGas(ctx, func(ctx sdk.Context) {
			res, err := k.ReverseResolve(ctx, &types.QueryReverseResolveRequest{Address: owner.String()})
			require.NoError(t, err)
			require.NotNil(t, res.PrimaryName)
			require.Equal(t, all[0], *res.PrimaryName, "the same name as before: the first in the owner index")
		})
	}
	require.Equal(t, reverseGas(10), reverseGas(40))

	// An address without names still resolves to nothing.
	ctx, k, _ := keeperWithNames(t, 2)
	res, err := k.ReverseResolve(ctx, &types.QueryReverseResolveRequest{Address: sdk.AccAddress([]byte("nobody______________")).String()})
	require.NoError(t, err)
	require.Nil(t, res.PrimaryName)
}

// An index entry whose record is gone is skipped, as GetNamesByOwnerAddr
// skips it.
func TestGetFirstNameByOwnerAddr_SkipsEntriesWithoutARecord(t *testing.T) {
	ctx, k, owner := keeperWithNames(t, 3)
	k.SetOwnerIndex(ctx, owner, "epix", "aaa-no-record")

	first, found := k.GetFirstNameByOwnerAddr(ctx, owner)
	require.True(t, found)
	require.Equal(t, "name000", first.Name)
	require.Equal(t, k.GetNamesByOwnerAddr(ctx, owner)[0], first)
}
