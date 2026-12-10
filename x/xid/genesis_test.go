package xid_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/xid"
	"github.com/cosmos/evm/x/xid/keeper"
	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"

	"cosmossdk.io/math"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

type noopBank struct{}

func (noopBank) SendCoinsFromAccountToModule(context.Context, sdk.AccAddress, string, sdk.Coins) error {
	return nil
}
func (noopBank) BurnCoins(context.Context, string, sdk.Coins) error { return nil }
func (noopBank) GetBalance(context.Context, sdk.AccAddress, string) sdk.Coin {
	return sdk.Coin{}
}

func (noopBank) SpendableCoin(context.Context, sdk.AccAddress, string) sdk.Coin {
	return sdk.Coin{}
}

func (noopBank) SendCoins(context.Context, sdk.AccAddress, sdk.AccAddress, sdk.Coins) error {
	return nil
}

var (
	genAlice = sdk.AccAddress([]byte("alice_______________"))
	genBob   = sdk.AccAddress([]byte("bob_________________"))
)

func newGenesisKeeper(t *testing.T, height int64) (sdk.Context, keeper.Keeper) {
	t.Helper()
	encCfg := moduletestutil.MakeTestEncodingConfig()
	key := storetypes.NewKVStoreKey(types.StoreKey)
	testCtx := testutil.DefaultContextWithDB(t, key, storetypes.NewTransientStoreKey("transient_test"))
	ctx := testCtx.Ctx.WithBlockHeight(height)
	k := keeper.NewKeeper(encCfg.Codec, key, authtypes.NewModuleAddress("gov").String(), noopBank{}, nil, nil)
	return ctx, k
}

func genesisTLD() types.TLDConfig {
	return types.TLDConfig{
		Tld:        "epix",
		Enabled:    true,
		PriceTiers: []types.PriceTier{{MaxLength: 64, Price: math.NewInt(1)}},
	}
}

func identityOf(t *testing.T, ctx sdk.Context, k keeper.Keeper, address string) types.LinkedIdentity {
	t.Helper()
	id, found := k.GetLinkedIdentityEntry(ctx, "epix", "alice", address)
	require.True(t, found, "identity %s of alice.epix", address)
	return id
}

func rlnHolders(ctx sdk.Context, k keeper.Keeper) map[string]string {
	out := map[string]string{}
	k.IterateRlnRoster(ctx, func(e types.RlnRosterEntry) bool {
		out[e.Commitment] = e.Address
		return false
	})
	return out
}

// An export and import keeps every identity record as it was: revoked
// identities stay revoked with their revocation height and time, and
// AddedAt is not reset to the import height.
func TestGenesis_RoundTripKeepsIdentityRecords(t *testing.T) {
	ctx, k := newGenesisKeeper(t, 100)
	k.SetTLDConfig(ctx, genesisTLD())
	_, err := k.RegisterName(ctx, xidtestutil.CommitForTest(ctx, k, &types.MsgRegisterName{Owner: genAlice.String(), Name: "alice", Tld: "epix"}))
	require.NoError(t, err)

	commitment := strings.Repeat("0", 63) + "1"
	link := func(address, rln string) {
		_, err := k.LinkIdentity(ctx, xidtestutil.SignLinkForTest(ctx.ChainID(), &types.MsgLinkIdentity{
			Owner: genAlice.String(), Name: "alice", Tld: "epix",
			Identity: types.LinkedIdentity{Address: address, Label: "device", RlnCommitment: rln},
		}))
		require.NoError(t, err)
	}
	link(xidtestutil.TestIdentityAddress("active"), commitment)
	link(xidtestutil.TestIdentityAddress("revoked"), "")

	ctx = ctx.WithBlockHeight(150)
	_, err = k.UnlinkIdentity(ctx, &types.MsgUnlinkIdentity{Owner: genAlice.String(), Name: "alice", Tld: "epix", Address: xidtestutil.TestIdentityAddress("revoked")})
	require.NoError(t, err)
	revokedBefore := identityOf(t, ctx, k, xidtestutil.TestIdentityAddress("revoked"))
	require.False(t, revokedBefore.Active)
	require.Equal(t, uint64(150), revokedBefore.RevokedAt)

	exported := xid.ExportGenesis(ctx, k)

	ctx2, k2 := newGenesisKeeper(t, 500)
	xid.InitGenesis(ctx2, k2, exported)

	revoked := identityOf(t, ctx2, k2, xidtestutil.TestIdentityAddress("revoked"))
	require.False(t, revoked.Active, "a revoked identity must stay revoked after import")
	require.Equal(t, uint64(150), revoked.RevokedAt)
	require.Equal(t, revokedBefore.RevokedAtTime, revoked.RevokedAtTime)
	require.Equal(t, uint64(100), revoked.AddedAt)

	active := identityOf(t, ctx2, k2, xidtestutil.TestIdentityAddress("active"))
	require.True(t, active.Active)
	require.Equal(t, uint64(100), active.AddedAt)
	require.Equal(t, commitment, active.RlnCommitment)
	require.Equal(t, map[string]string{commitment: xidtestutil.TestIdentityAddress("active")}, rlnHolders(ctx2, k2))

	// Both addresses still belong to alice.epix only.
	for _, address := range []string{xidtestutil.TestIdentityAddress("active"), xidtestutil.TestIdentityAddress("revoked")} {
		tld, name, found := k2.GetLinkedIdentityOwner(ctx2, address)
		require.True(t, found)
		require.Equal(t, "epix", tld)
		require.Equal(t, "alice", name)
	}

	// The content root and the whole xID state digest match the ones before.
	rootBefore, found := k.GetContentRoot(ctx, "epix", "alice")
	require.True(t, found)
	rootAfter, found := k2.GetContentRoot(ctx2, "epix", "alice")
	require.True(t, found)
	require.Equal(t, rootBefore.Root, rootAfter.Root)
	require.Equal(t, k.RecomputeAndStoreStateDigest(ctx), k2.RecomputeAndStoreStateDigest(ctx2))
}

// A genesis entry written by hand without revocation data (no "active"
// field) still imports as an active identity, as it did before.
func TestGenesis_IdentityWithoutRevocationDataImportsActive(t *testing.T) {
	ctx, k := newGenesisKeeper(t, 1)
	gen := types.DefaultGenesisState()
	gen.Tlds = []types.TLDConfig{genesisTLD()}
	gen.Names = []types.NameEntry{{
		Record:           types.NameRecord{Name: "alice", Tld: "epix", Owner: genAlice.String()},
		LinkedIdentities: []types.LinkedIdentity{{Address: xidtestutil.TestIdentityAddress("handwritten"), Label: "device"}},
	}}
	xid.InitGenesis(ctx, k, gen)

	id := identityOf(t, ctx, k, xidtestutil.TestIdentityAddress("handwritten"))
	require.True(t, id.Active)
	require.Equal(t, uint64(0), id.RevokedAt)
	require.Equal(t, uint64(1), id.AddedAt)
}

// A name above the cap in genesis keeps all its records and does not stop
// the chain from starting, but it cannot add another one.
func TestGenesis_NameAboveCapImportsButCannotGrow(t *testing.T) {
	ctx, k := newGenesisKeeper(t, 1)
	identities := make([]types.LinkedIdentity, 0, types.MaxLinkedIdentitiesPerName+1)
	for i := 0; i <= types.MaxLinkedIdentitiesPerName; i++ {
		identities = append(identities, types.LinkedIdentity{
			Address: xidtestutil.TestIdentityAddress(fmt.Sprintf("genesis%03d", i)), Label: "device", AddedAt: 1, Active: true,
		})
	}
	gen := types.DefaultGenesisState()
	gen.Tlds = []types.TLDConfig{genesisTLD()}
	gen.Names = []types.NameEntry{
		{Record: types.NameRecord{Name: "alice", Tld: "epix", Owner: genAlice.String()}, LinkedIdentities: identities},
		{Record: types.NameRecord{Name: "bob", Tld: "epix", Owner: genBob.String()}},
	}

	require.NotPanics(t, func() { xid.InitGenesis(ctx, k, gen) })
	require.Equal(t, types.MaxLinkedIdentitiesPerName+1, k.CountLinkedIdentities(ctx, "epix", "alice"))

	_, err := k.LinkIdentity(ctx, xidtestutil.SignLinkForTest(ctx.ChainID(), &types.MsgLinkIdentity{
		Owner: genAlice.String(), Name: "alice", Tld: "epix",
		Identity: types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("onemore"), Label: "device"},
	}))
	require.ErrorIs(t, err, types.ErrTooManyLinkedIdentities)

	// The imported addresses still belong to alice.epix only.
	_, err = k.LinkIdentity(ctx, xidtestutil.SignLinkForTest(ctx.ChainID(), &types.MsgLinkIdentity{
		Owner: genBob.String(), Name: "bob", Tld: "epix",
		Identity: types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("genesis000"), Label: "device"},
	}))
	require.ErrorIs(t, err, types.ErrIdentityAlreadyLinked)
}

// Two owner strings can share one owner count key: the key holds 20 address
// bytes, and a binary before v0.7.6 let a name be transferred to a longer
// address. The import must add such names up, as the live chain did, and
// give the same count on every node. It used to write one total per owner
// string in Go map order, so the stored count was 1 or 2 here, by chance.
func TestGenesis_OwnerCountDoesNotDependOnMapOrder(t *testing.T) {
	long := sdk.AccAddress(append(append([]byte{}, genBob.Bytes()...), []byte("xxxxxxxxxxxx")...))
	gen := types.DefaultGenesisState()
	gen.Tlds = []types.TLDConfig{genesisTLD()}
	gen.Names = []types.NameEntry{
		{Record: types.NameRecord{Name: "alpha", Tld: "epix", Owner: genBob.String()}},
		{Record: types.NameRecord{Name: "bravo", Tld: "epix", Owner: genBob.String()}},
		{Record: types.NameRecord{Name: "charlie", Tld: "epix", Owner: long.String()}},
		{Record: types.NameRecord{Name: "delta", Tld: "epix", Owner: genAlice.String()}},
	}

	for i := 0; i < 100; i++ {
		ctx, k := newGenesisKeeper(t, 1)
		xid.InitGenesis(ctx, k, gen)
		require.Equal(t, uint64(3), k.GetOwnerCount(ctx, genBob), "import %d", i)
		require.Equal(t, uint64(1), k.GetOwnerCount(ctx, genAlice))
		// The count key is shared, but each address lists only its own names.
		require.Len(t, k.GetNamesByOwnerAddr(ctx, genBob), 2)
		require.Len(t, k.GetNamesByOwnerAddr(ctx, long), 1)
	}
}
