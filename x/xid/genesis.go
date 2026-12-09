package xid

import (
	"github.com/cosmos/evm/x/xid/keeper"
	"github.com/cosmos/evm/x/xid/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// InitGenesis initializes the xid module's state from a provided genesis state.
func InitGenesis(ctx sdk.Context, k keeper.Keeper, genState *types.GenesisState) {
	// Validate genesis
	if err := genState.Validate(); err != nil {
		panic(err)
	}

	// Set params
	if err := k.SetParams(ctx, genState.Params); err != nil {
		panic(err)
	}

	// Set TLD configs
	for _, tld := range genState.Tlds {
		k.SetTLDConfig(ctx, tld)
	}

	// Set name entries and build owner/TLD counts. The owner count is added
	// up in the store, name by name, as the live chain does: two owner strings
	// can share one count key (the key holds 20 address bytes), and writing
	// per-string totals from a Go map would leave whichever came last, in an
	// order that differs between nodes.
	tldCounts := make(map[string]uint64)
	for _, entry := range genState.Names {
		k.SetNameRecord(ctx, entry.Record)

		ownerAddr, err := sdk.AccAddressFromBech32(entry.Record.Owner)
		if err != nil {
			panic(err)
		}
		k.SetOwnerIndex(ctx, ownerAddr, entry.Record.Tld, entry.Record.Name)
		k.IncrementOwnerCount(ctx, ownerAddr)
		tldCounts[entry.Record.Tld]++

		if entry.Profile != nil {
			k.SetProfileRecord(ctx, entry.Record.Tld, entry.Record.Name, *entry.Profile)
		}

		for _, dns := range entry.DnsRecords {
			k.SetDNSRecordEntry(ctx, entry.Record.Tld, entry.Record.Name, dns)
		}

		for _, identity := range entry.LinkedIdentities {
			if err := k.ImportLinkedIdentityEntry(ctx, entry.Record.Tld, entry.Record.Name, identity); err != nil {
				panic(err)
			}
		}

		if len(entry.LinkedIdentities) > 0 {
			k.RecomputeAndStoreContentRoot(ctx, entry.Record.Tld, entry.Record.Name)
		}
	}

	// Primary names, burned fee totals and the addresses of removed
	// identities. A genesis file from before these fields existed has none of
	// them, and then nothing is written here, as before.
	for _, primary := range genState.PrimaryNames {
		ownerAddr, err := sdk.AccAddressFromBech32(primary.Owner)
		if err != nil {
			panic(err)
		}
		k.SetPrimaryNameEntry(ctx, ownerAddr, primary.Tld, primary.Name)
	}
	if total, err := types.ParseFeesBurned(genState.TotalFeesBurned); err != nil {
		panic(err)
	} else if total.IsPositive() {
		k.AddGlobalFeesBurned(ctx, total)
	}
	for _, burned := range genState.TldFeesBurned {
		amount, err := types.ParseFeesBurned(burned.Amount)
		if err != nil {
			panic(err)
		}
		if amount.IsPositive() {
			k.AddTLDFeesBurned(ctx, burned.Tld, amount)
		}
	}
	for _, removed := range genState.RemovedIdentities {
		if err := k.ImportRemovedIdentity(ctx, removed); err != nil {
			panic(err)
		}
	}

	// Persist global name count
	k.SetGlobalNameCount(ctx, uint64(len(genState.Names)))

	// Persist TLD name counts
	for tld, count := range tldCounts {
		k.SetTLDNameCount(ctx, tld, count)
	}

	// Compute initial state digest
	k.RecomputeAndStoreStateDigest(ctx)
}

// ExportGenesis returns the xid module's exported genesis state.
func ExportGenesis(ctx sdk.Context, k keeper.Keeper) *types.GenesisState {
	params := k.GetParams(ctx)
	tlds := k.GetAllTLDs(ctx)

	var names []types.NameEntry
	k.IterateNameRecords(ctx, func(record types.NameRecord) bool {
		entry := types.NameEntry{
			Record:           record,
			DnsRecords:       k.GetAllDNSRecords(ctx, record.Tld, record.Name),
			LinkedIdentities: k.GetAllLinkedIdentities(ctx, record.Tld, record.Name),
		}

		profile, found := k.GetProfileRecord(ctx, record.Tld, record.Name)
		if found {
			entry.Profile = &profile
		}

		names = append(names, entry)
		return false
	})

	// A primary name entry only counts while its owner still owns the name
	// (the queries ignore it otherwise), so only those are exported.
	primaryNames := []types.PrimaryNameEntry{}
	k.IteratePrimaryNames(ctx, func(owner sdk.AccAddress, tld, name string) bool {
		if record, found := k.GetNameRecord(ctx, tld, name); found && record.Owner == owner.String() {
			primaryNames = append(primaryNames, types.PrimaryNameEntry{Owner: owner.String(), Tld: tld, Name: name})
		}
		return false
	})

	tldFeesBurned := []types.TLDFeesBurnedEntry{}
	for _, tld := range tlds {
		if amount := k.GetTLDFeesBurned(ctx, tld.Tld); amount.IsPositive() {
			tldFeesBurned = append(tldFeesBurned, types.TLDFeesBurnedEntry{Tld: tld.Tld, Amount: amount.String()})
		}
	}

	removedIdentities := []types.RemovedIdentityEntry{}
	k.IterateRemovedIdentities(ctx, func(removed types.RemovedIdentityEntry) bool {
		removedIdentities = append(removedIdentities, removed)
		return false
	})

	return &types.GenesisState{
		Params:            params,
		Tlds:              tlds,
		Names:             names,
		PrimaryNames:      primaryNames,
		TotalFeesBurned:   k.GetGlobalFeesBurned(ctx).String(),
		TldFeesBurned:     tldFeesBurned,
		RemovedIdentities: removedIdentities,
	}
}
