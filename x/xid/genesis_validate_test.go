package xid_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/xid"
	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

func genesisWithNames(names ...types.NameEntry) *types.GenesisState {
	gen := types.DefaultGenesisState()
	gen.Tlds = []types.TLDConfig{genesisTLD()}
	gen.Names = names
	return gen
}

// Validate must refuse a file whose records the live code could never reach
// (every lookup lowercases the name and TLD, and the owner check compares the
// canonical address string), a file that loses a record on import (two DNS
// records on one key), and a file that makes InitGenesis panic.
func TestGenesisValidate_RefusesStateTheChainCannotUse(t *testing.T) {
	commitment := strings.Repeat("0", 63) + "1"
	name := func(n, owner string) types.NameEntry {
		return types.NameEntry{Record: types.NameRecord{Name: n, Tld: "epix", Owner: owner}}
	}
	withIdentities := func(n, owner string, ids ...types.LinkedIdentity) types.NameEntry {
		e := name(n, owner)
		e.LinkedIdentities = ids
		return e
	}
	withDNS := func(records ...types.DNSRecord) types.NameEntry {
		e := name("alice", genAlice.String())
		e.DnsRecords = records
		return e
	}

	cases := map[string]struct {
		names []types.NameEntry
		want  string
	}{
		"mixed-case name":        {[]types.NameEntry{name("Alice", genAlice.String())}, "must be lowercase"},
		"empty name":             {[]types.NameEntry{name("", genAlice.String())}, "name cannot be empty"},
		"name with other bytes":  {[]types.NameEntry{name("has space.and.dots", genAlice.String())}, "lowercase alphanumeric"},
		"owner is not bech32":    {[]types.NameEntry{name("alice", "not-an-address")}, "invalid owner"},
		"empty owner":            {[]types.NameEntry{name("alice", "")}, "invalid owner"},
		"uppercase owner":        {[]types.NameEntry{name("alice", strings.ToUpper(genAlice.String()))}, "canonical form"},
		"DNS type above 16 bits": {[]types.NameEntry{withDNS(types.DNSRecord{RecordType: 65537, Value: "6.6.6.6"})}, "above the maximum"},
		"duplicate DNS type": {[]types.NameEntry{withDNS(
			types.DNSRecord{RecordType: 1, Value: "1.1.1.1"}, types.DNSRecord{RecordType: 1, Value: "2.2.2.2"},
		)}, "duplicate DNS record type"},
		"identity address on two names": {[]types.NameEntry{
			withIdentities("alice", genAlice.String(), types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("same")}),
			withIdentities("bob", genBob.String(), types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("same")}),
		}, "already linked to alice.epix"},
		"identity address twice on one name": {[]types.NameEntry{
			withIdentities("alice", genAlice.String(), types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("same")}, types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("same")}),
		}, "already linked to alice.epix"},
		"malformed RLN commitment": {[]types.NameEntry{
			withIdentities("alice", genAlice.String(), types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("dev"), RlnCommitment: "zz"}),
		}, "64 hex characters"},
		"RLN commitment on two identities": {[]types.NameEntry{
			withIdentities("alice", genAlice.String(), types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("dev1"), RlnCommitment: commitment}),
			withIdentities("bob", genBob.String(), types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("dev2"), RlnCommitment: commitment}),
		}, "already held by"},
	}
	for label, tc := range cases {
		t.Run(label, func(t *testing.T) {
			err := genesisWithNames(tc.names...).Validate()
			require.ErrorContains(t, err, tc.want)
		})
	}

	t.Run("uppercase TLD", func(t *testing.T) {
		gen := types.DefaultGenesisState()
		up := genesisTLD()
		up.Tld = "EPIX"
		gen.Tlds = []types.TLDConfig{up}
		require.ErrorContains(t, gen.Validate(), "must be lowercase")
	})
}

// A price tier written without a price decodes to a nil Int. Validate used to
// panic on it (and so did `genesis validate`); now it returns an error. Tiers
// the TLD messages refuse are refused here too.
func TestGenesisValidate_PriceTiers(t *testing.T) {
	file := func(tiers string) json.RawMessage {
		return json.RawMessage(`{"params":{"fee_denom":"aepix","min_name_length":1,"max_name_length":64},` +
			`"tlds":[{"tld":"epix","enabled":true,"price_tiers":` + tiers + `}]}`)
	}

	var err error
	require.NotPanics(t, func() {
		err = xid.AppModuleBasic{}.ValidateGenesis(nil, nil, file(`[{"max_length":5}]`))
	})
	require.ErrorContains(t, err, "has no price")

	err = xid.AppModuleBasic{}.ValidateGenesis(nil, nil, file(`[{"max_length":0,"price":"0"}]`))
	require.ErrorIs(t, err, types.ErrInvalidPriceTier)
	err = xid.AppModuleBasic{}.ValidateGenesis(nil, nil, file(`[{"max_length":5,"price":"2"},{"max_length":3,"price":"1"}]`))
	require.ErrorIs(t, err, types.ErrInvalidPriceTier)

	require.NoError(t, xid.AppModuleBasic{}.ValidateGenesis(nil, nil, file(`[{"max_length":5,"price":"2"}]`)))
	require.NoError(t, types.DefaultGenesisState().Validate())
}

// The export of a chain must always pass Validate, including records the
// messages would refuse today: before v0.7.6 the precompile wrote profiles,
// DNS records and identities without the size and type checks, and a name
// could be transferred to an address longer than 20 bytes.
func TestGenesisValidate_AcceptsAChainsOwnExport(t *testing.T) {
	ctx, k := newGenesisKeeper(t, 100)
	k.SetTLDConfig(ctx, genesisTLD())
	for _, n := range []string{"alice", "second"} {
		_, err := k.RegisterName(ctx, xidtestutil.CommitForTest(ctx, k, &types.MsgRegisterName{Owner: genAlice.String(), Name: n, Tld: "epix"}))
		require.NoError(t, err)
	}
	commitment := strings.Repeat("0", 63) + "1"
	for _, id := range []types.LinkedIdentity{
		{Address: xidtestutil.TestIdentityAddress("active"), Label: "device", RlnCommitment: commitment},
		{Address: xidtestutil.TestIdentityAddress("revoked"), Label: "device"},
	} {
		_, err := k.LinkIdentity(ctx, xidtestutil.SignLinkForTest(ctx.ChainID(), &types.MsgLinkIdentity{Owner: genAlice.String(), Name: "alice", Tld: "epix", Identity: id}))
		require.NoError(t, err)
	}
	_, err := k.UnlinkIdentity(ctx, &types.MsgUnlinkIdentity{Owner: genAlice.String(), Name: "alice", Tld: "epix", Address: xidtestutil.TestIdentityAddress("revoked")})
	require.NoError(t, err)

	// Records as an earlier binary could write them.
	k.SetProfileRecord(ctx, "epix", "alice", types.Profile{Bio: strings.Repeat("b", types.MaxBioLength+300)})
	k.SetDNSRecordEntry(ctx, "epix", "alice", types.DNSRecord{RecordType: 4242, Value: strings.Repeat("v", types.MaxDNSValueLength+1), Ttl: 1})
	k.SetDNSRecordEntry(ctx, "epix", "alice", types.DNSRecord{RecordType: types.DNSRecordTypeA})
	long := sdk.AccAddress(append(append([]byte{}, genBob.Bytes()...), []byte("xxxxxxxxxxxx")...))
	k.SetNameRecord(ctx, types.NameRecord{Name: "second", Tld: "epix", Owner: long.String()})

	exported := xid.ExportGenesis(ctx, k)
	require.NoError(t, exported.Validate())

	// The same holds after the file went through JSON, as it does on disk.
	bz, err := json.Marshal(exported)
	require.NoError(t, err)
	require.NoError(t, xid.AppModuleBasic{}.ValidateGenesis(nil, nil, bz))

	ctx2, k2 := newGenesisKeeper(t, 1)
	require.NotPanics(t, func() { xid.InitGenesis(ctx2, k2, exported) })
}
