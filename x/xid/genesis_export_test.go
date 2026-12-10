package xid_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/xid"
	"github.com/cosmos/evm/x/xid/keeper"
	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// throughJSON writes a genesis state to JSON and reads it back, as the module
// does when the state goes to a genesis file and comes back from it.
func throughJSON(t *testing.T, gen *types.GenesisState) *types.GenesisState {
	t.Helper()
	bz, err := json.Marshal(gen)
	require.NoError(t, err)
	require.NoError(t, xid.AppModuleBasic{}.ValidateGenesis(nil, nil, bz))
	var out types.GenesisState
	require.NoError(t, json.Unmarshal(bz, &out))
	return &out
}

func reverseName(t *testing.T, ctx sdk.Context, k keeper.Keeper, owner sdk.AccAddress) string {
	t.Helper()
	res, err := k.ReverseResolve(ctx, &types.QueryReverseResolveRequest{Address: owner.String()})
	require.NoError(t, err)
	if res.PrimaryName == nil {
		return ""
	}
	return res.PrimaryName.Name
}

// An export used to carry only params, TLDs and names. After an import no
// owner had a primary name (reverse resolution fell back to each owner's
// first name, and the next name anyone sent them became their primary), the
// burned fee totals read zero, and an address removed from a name was free
// to be linked to another name. The export now carries all three.
func TestGenesis_RoundTripKeepsPrimaryNamesFeesAndRemovedIdentities(t *testing.T) {
	ctx, k := newGenesisKeeper(t, 100)
	tld := genesisTLD()
	tld.PriceTiers = []types.PriceTier{{MaxLength: 64, Price: math.NewInt(250)}}
	k.SetTLDConfig(ctx, tld)

	register := func(owner sdk.AccAddress, name string) {
		_, err := k.RegisterName(ctx, xidtestutil.CommitForTest(ctx, k, &types.MsgRegisterName{Owner: owner.String(), Name: name, Tld: "epix"}))
		require.NoError(t, err)
	}
	mallory := sdk.AccAddress([]byte("mallory_____________"))
	for _, name := range []string{"alice", "mid", "zed"} {
		register(genAlice, name)
	}
	register(genBob, "bob")
	register(mallory, "zz-gift")

	// Alice picks zed, not her first name.
	_, err := k.SetPrimaryName(ctx, &types.MsgSetPrimaryName{Owner: genAlice.String(), Name: "zed", Tld: "epix"})
	require.NoError(t, err)

	// Alice links two identities, then unlinks and removes one of them.
	for _, address := range []string{xidtestutil.TestIdentityAddress("kept"), xidtestutil.TestIdentityAddress("removed")} {
		_, err := k.LinkIdentity(ctx, xidtestutil.SignLinkForTest(ctx.ChainID(), &types.MsgLinkIdentity{
			Owner: genAlice.String(), Name: "alice", Tld: "epix", Identity: types.LinkedIdentity{Address: address, Label: "device"},
		}))
		require.NoError(t, err)
	}
	_, err = k.UnlinkIdentity(ctx, &types.MsgUnlinkIdentity{Owner: genAlice.String(), Name: "alice", Tld: "epix", Address: xidtestutil.TestIdentityAddress("removed")})
	require.NoError(t, err)
	_, err = k.RemoveIdentity(ctx, &types.MsgRemoveIdentity{Owner: genAlice.String(), Name: "alice", Tld: "epix", Address: xidtestutil.TestIdentityAddress("removed")})
	require.NoError(t, err)

	require.Equal(t, "zed", reverseName(t, ctx, k, genAlice))
	require.Equal(t, math.NewInt(5*250), k.GetGlobalFeesBurned(ctx))

	exported := xid.ExportGenesis(ctx, k)
	require.Len(t, exported.PrimaryNames, 3)
	require.Equal(t, "1250", exported.TotalFeesBurned)
	require.Equal(t, []types.TLDFeesBurnedEntry{{Tld: "epix", Amount: "1250"}}, exported.TldFeesBurned)
	require.Equal(t, []types.RemovedIdentityEntry{{Address: xidtestutil.TestIdentityAddress("removed"), Tld: "epix", Name: "alice"}}, exported.RemovedIdentities)

	ctx2, k2 := newGenesisKeeper(t, 500)
	xid.InitGenesis(ctx2, k2, throughJSON(t, exported))

	// Primary names and reverse resolution are as before.
	pTld, pName, found := k2.GetPrimaryNameEntry(ctx2, genAlice)
	require.True(t, found)
	require.Equal(t, "epix", pTld)
	require.Equal(t, "zed", pName)
	require.Equal(t, "zed", reverseName(t, ctx2, k2, genAlice))
	require.Equal(t, "bob", reverseName(t, ctx2, k2, genBob))

	// A name sent to Bob does not become his primary name.
	_, err = k2.TransferName(ctx2, &types.MsgTransferName{Owner: mallory.String(), NewOwner: genBob.String(), Name: "zz-gift", Tld: "epix"})
	require.NoError(t, err)
	require.Equal(t, "bob", reverseName(t, ctx2, k2, genBob))

	// The burned fee totals are as before.
	require.Equal(t, math.NewInt(1250), k2.GetGlobalFeesBurned(ctx2))
	require.Equal(t, math.NewInt(1250), k2.GetTLDFeesBurned(ctx2, "epix"))
	stats, err := k2.GetStats(ctx2, &types.QueryGetStatsRequest{})
	require.NoError(t, err)
	require.Equal(t, "1250", stats.TotalFeesBurned)
	require.Equal(t, uint64(5), stats.TotalNames)

	// The removed address is still bound to alice.epix: another name cannot
	// link it, alice.epix can.
	_, name, found := k2.GetLinkedIdentityOwner(ctx2, xidtestutil.TestIdentityAddress("removed"))
	require.True(t, found)
	require.Equal(t, "alice", name)
	_, err = k2.LinkIdentity(ctx2, xidtestutil.SignLinkForTest(ctx2.ChainID(), &types.MsgLinkIdentity{
		Owner: genBob.String(), Name: "bob", Tld: "epix", Identity: types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("removed"), Label: "device"},
	}))
	require.ErrorIs(t, err, types.ErrIdentityAlreadyLinked)
	res, err := k2.ReverseResolveByIdentity(ctx2, &types.QueryReverseResolveByIdentityRequest{Address: xidtestutil.TestIdentityAddress("removed")})
	require.NoError(t, err)
	require.Nil(t, res.NameRecord, "a removed identity does not resolve to its name")
	_, err = k2.LinkIdentity(ctx2, xidtestutil.SignLinkForTest(ctx2.ChainID(), &types.MsgLinkIdentity{
		Owner: genAlice.String(), Name: "alice", Tld: "epix", Identity: types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("removed"), Label: "back"},
	}))
	require.NoError(t, err)

	// A second export of an untouched import gives the same file.
	ctx3, k3 := newGenesisKeeper(t, 900)
	xid.InitGenesis(ctx3, k3, throughJSON(t, exported))
	again, err := json.Marshal(xid.ExportGenesis(ctx3, k3))
	require.NoError(t, err)
	first, err := json.Marshal(exported)
	require.NoError(t, err)
	require.JSONEq(t, string(first), string(again))
}

// A genesis file written before the new fields existed imports exactly as it
// did: no owner has a primary name, the burned totals are zero, and no
// removed identity is bound.
func TestGenesis_FileWithoutTheNewFieldsImportsAsBefore(t *testing.T) {
	file := `{
		"params": {"fee_denom": "aepix", "min_name_length": 1, "max_name_length": 64},
		"tlds": [{"tld": "epix", "enabled": true, "price_tiers": [{"max_length": 64, "price": "1"}]}],
		"names": [
			{"record": {"name": "mid", "tld": "epix", "owner": "` + genAlice.String() + `"}, "profile": null, "dns_records": [], "linked_identities": []},
			{"record": {"name": "alice", "tld": "epix", "owner": "` + genAlice.String() + `"}}
		]
	}`
	require.NoError(t, xid.AppModuleBasic{}.ValidateGenesis(nil, nil, json.RawMessage(file)))
	var gen types.GenesisState
	require.NoError(t, json.Unmarshal([]byte(file), &gen))

	ctx, k := newGenesisKeeper(t, 1)
	xid.InitGenesis(ctx, k, &gen)

	_, _, found := k.GetPrimaryNameEntry(ctx, genAlice)
	require.False(t, found)
	require.Equal(t, "alice", reverseName(t, ctx, k, genAlice), "the first name of the owner index, as before")
	require.True(t, k.GetGlobalFeesBurned(ctx).IsZero())
	require.True(t, k.GetTLDFeesBurned(ctx, "epix").IsZero())
	require.Equal(t, uint64(2), k.GetOwnerCount(ctx, genAlice))

	exported := xid.ExportGenesis(ctx, k)
	require.Empty(t, exported.PrimaryNames)
	require.Empty(t, exported.TldFeesBurned)
	require.Empty(t, exported.RemovedIdentities)
	require.Equal(t, "0", exported.TotalFeesBurned)
}

// A primary name entry that points at a name its owner no longer owns is
// ignored by every query. It is left out of the export, so the export always
// passes validation.
func TestGenesis_ExportLeavesOutStalePrimaryNames(t *testing.T) {
	ctx, k := newGenesisKeeper(t, 100)
	k.SetTLDConfig(ctx, genesisTLD())
	for owner, name := range map[string]string{genAlice.String(): "alice", genBob.String(): "bob"} {
		_, err := k.RegisterName(ctx, xidtestutil.CommitForTest(ctx, k, &types.MsgRegisterName{Owner: owner, Name: name, Tld: "epix"}))
		require.NoError(t, err)
	}
	k.SetPrimaryNameEntry(ctx, genAlice, "epix", "bob")

	exported := xid.ExportGenesis(ctx, k)
	require.Equal(t, []types.PrimaryNameEntry{{Owner: genBob.String(), Tld: "epix", Name: "bob"}}, exported.PrimaryNames)
	require.NoError(t, exported.Validate())
}

func TestGenesisValidate_NewFields(t *testing.T) {
	long := sdk.AccAddress(append(append([]byte{}, genAlice.Bytes()...), []byte("xxxxxxxxxxxx")...))
	base := func() *types.GenesisState {
		return genesisWithNames(
			types.NameEntry{
				Record:           types.NameRecord{Name: "alice", Tld: "epix", Owner: genAlice.String()},
				LinkedIdentities: []types.LinkedIdentity{{Address: xidtestutil.TestIdentityAddress("linked")}},
			},
			types.NameEntry{Record: types.NameRecord{Name: "bob", Tld: "epix", Owner: genBob.String()}},
			types.NameEntry{Record: types.NameRecord{Name: "long", Tld: "epix", Owner: long.String()}},
		)
	}
	primary := func(owner, name string) types.PrimaryNameEntry {
		return types.PrimaryNameEntry{Owner: owner, Tld: "epix", Name: name}
	}
	removed := func(address, name string) types.RemovedIdentityEntry {
		return types.RemovedIdentityEntry{Address: address, Tld: "epix", Name: name}
	}

	ok := base()
	ok.PrimaryNames = []types.PrimaryNameEntry{primary(genAlice.String(), "alice"), primary(genBob.String(), "bob")}
	ok.TotalFeesBurned = "30"
	ok.TldFeesBurned = []types.TLDFeesBurnedEntry{{Tld: "epix", Amount: "30"}}
	ok.RemovedIdentities = []types.RemovedIdentityEntry{removed(xidtestutil.TestIdentityAddress("gone"), "alice"), removed(xidtestutil.TestIdentityAddress("gone2"), "bob")}
	require.NoError(t, ok.Validate())

	cases := map[string]struct {
		change func(gen *types.GenesisState)
		want   string
	}{
		"primary name that is not registered": {func(gen *types.GenesisState) {
			gen.PrimaryNames = []types.PrimaryNameEntry{primary(genAlice.String(), "nobody")}
		}, "is not a registered name"},
		"primary name owned by someone else": {func(gen *types.GenesisState) {
			gen.PrimaryNames = []types.PrimaryNameEntry{primary(genAlice.String(), "bob")}
		}, "is owned by"},
		"two primary names for one owner": {func(gen *types.GenesisState) {
			gen.PrimaryNames = []types.PrimaryNameEntry{primary(genAlice.String(), "alice"), primary(genAlice.String(), "alice")}
		}, "more than one primary name"},
		"primary name owner that is not an address": {func(gen *types.GenesisState) {
			gen.PrimaryNames = []types.PrimaryNameEntry{primary("nope", "alice")}
		}, "invalid owner"},
		"primary name owner that is not 20 bytes": {func(gen *types.GenesisState) {
			gen.PrimaryNames = []types.PrimaryNameEntry{primary(long.String(), "long")}
		}, "must be 20 bytes"},
		"total that is not a number": {func(gen *types.GenesisState) { gen.TotalFeesBurned = "many" }, "invalid burned fee amount"},
		"negative total":             {func(gen *types.GenesisState) { gen.TotalFeesBurned = "-1" }, "is negative"},
		"burned fees of an unknown TLD": {func(gen *types.GenesisState) {
			gen.TldFeesBurned = []types.TLDFeesBurnedEntry{{Tld: "nope", Amount: "1"}}
		}, "non-existent TLD"},
		"burned fees of a TLD twice": {func(gen *types.GenesisState) {
			gen.TldFeesBurned = []types.TLDFeesBurnedEntry{{Tld: "epix", Amount: "1"}, {Tld: "epix", Amount: "2"}}
		}, "duplicate burned fees"},
		"burned fees of a TLD that are not a number": {func(gen *types.GenesisState) {
			gen.TldFeesBurned = []types.TLDFeesBurnedEntry{{Tld: "epix", Amount: "1.5"}}
		}, "invalid burned fee amount"},
		"removed identity without an address": {func(gen *types.GenesisState) {
			gen.RemovedIdentities = []types.RemovedIdentityEntry{removed("", "alice")}
		}, "has no address"},
		"removed identity of an unknown name": {func(gen *types.GenesisState) {
			gen.RemovedIdentities = []types.RemovedIdentityEntry{removed(xidtestutil.TestIdentityAddress("gone"), "nobody")}
		}, "non-existent name"},
		"removed identity that is also linked": {func(gen *types.GenesisState) {
			gen.RemovedIdentities = []types.RemovedIdentityEntry{removed(xidtestutil.TestIdentityAddress("linked"), "bob")}
		}, "already bound to alice.epix"},
		"removed identity listed twice": {func(gen *types.GenesisState) {
			gen.RemovedIdentities = []types.RemovedIdentityEntry{removed(xidtestutil.TestIdentityAddress("gone"), "alice"), removed(xidtestutil.TestIdentityAddress("gone"), "bob")}
		}, "already bound to alice.epix"},
	}
	for label, tc := range cases {
		t.Run(label, func(t *testing.T) {
			gen := base()
			tc.change(gen)
			require.ErrorContains(t, gen.Validate(), tc.want)
		})
	}
}
