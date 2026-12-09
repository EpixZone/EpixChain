package types

import (
	"fmt"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// DefaultGenesisState returns the default genesis state with the .epix TLD
func DefaultGenesisState() *GenesisState {
	return &GenesisState{
		Params: DefaultParams(),
		Tlds: []TLDConfig{
			DefaultEpixTLD(),
		},
		Names:             []NameEntry{},
		PrimaryNames:      []PrimaryNameEntry{},
		TldFeesBurned:     []TLDFeesBurnedEntry{},
		RemovedIdentities: []RemovedIdentityEntry{},
	}
}

// ParseFeesBurned reads a burned fee total from genesis. An empty string is
// zero, so a genesis file from before the totals were exported still loads.
func ParseFeesBurned(amount string) (math.Int, error) {
	if amount == "" {
		return math.ZeroInt(), nil
	}
	value, ok := math.NewIntFromString(amount)
	if !ok {
		return math.Int{}, fmt.Errorf("invalid burned fee amount %q", amount)
	}
	if value.IsNegative() {
		return math.Int{}, fmt.Errorf("burned fee amount %q is negative", amount)
	}
	return value, nil
}

// DefaultEpixTLD returns the default .epix TLD configuration
func DefaultEpixTLD() TLDConfig {
	epix18 := math.NewIntWithDecimal(1, 18) // 10^18 (1 EPIX in aepix)

	return TLDConfig{
		Tld:     "epix",
		Enabled: true,
		PriceTiers: []PriceTier{
			{MaxLength: 1, Price: math.NewInt(100_000_000).Mul(epix18)},     // 100M EPIX
			{MaxLength: 2, Price: math.NewInt(1_000_000).Mul(epix18)},       // 1M EPIX
			{MaxLength: 3, Price: math.NewInt(500_000).Mul(epix18)},         // 500K EPIX
			{MaxLength: 4, Price: math.NewInt(100_000).Mul(epix18)},         // 100K EPIX
			{MaxLength: 4294967295, Price: math.NewInt(10_000).Mul(epix18)}, // 10K EPIX (5+ chars)
		},
	}
}

// Validate checks that the genesis state can be imported and used: every key
// InitGenesis writes must be the one the live code reads, and nothing in the
// file may make InitGenesis panic.
//
// It does not apply every limit the messages apply today. Profiles, DNS
// values and TTLs, identity labels and address lengths were not checked on
// the precompile path before v0.7.6, so a chain's own export can hold
// records above those limits, and it must still import.
func (gs GenesisState) Validate() error {
	if err := gs.Params.Validate(); err != nil {
		return fmt.Errorf("invalid params: %w", err)
	}

	tldMap := make(map[string]bool)
	for _, tld := range gs.Tlds {
		if err := ValidateTLD(tld.Tld); err != nil {
			return fmt.Errorf("invalid TLD %q: %w", tld.Tld, err)
		}
		// Every lookup lowercases the TLD first, so a config stored under
		// another spelling would never be found.
		if tld.Tld != NormalizeTLD(tld.Tld) {
			return fmt.Errorf("invalid TLD %q: must be lowercase", tld.Tld)
		}
		if tldMap[tld.Tld] {
			return fmt.Errorf("duplicate TLD: %s", tld.Tld)
		}
		tldMap[tld.Tld] = true

		if len(tld.PriceTiers) == 0 {
			return fmt.Errorf("TLD %q must have at least one price tier", tld.Tld)
		}
		for i, tier := range tld.PriceTiers {
			// A tier written without a price decodes to a nil Int, which
			// panics on use.
			if tier.Price.IsNil() {
				return fmt.Errorf("TLD %q: price tier %d has no price", tld.Tld, i)
			}
		}
		if err := ValidatePriceTiers(tld.PriceTiers); err != nil {
			return fmt.Errorf("TLD %q: %w", tld.Tld, err)
		}
	}

	nameOwners := make(map[string]string)
	nameMap := make(map[string]bool)
	// The identity reverse index and the RLN commitment index each hold one
	// entry per key for the whole chain.
	identityNames := make(map[string]string)
	commitmentHolders := make(map[string]string)
	for _, entry := range gs.Names {
		fullName := entry.Record.Name + "." + entry.Record.Tld
		if nameMap[fullName] {
			return fmt.Errorf("duplicate name: %s", fullName)
		}
		nameMap[fullName] = true

		if !tldMap[entry.Record.Tld] {
			return fmt.Errorf("name %q references non-existent TLD %q", fullName, entry.Record.Tld)
		}

		// Every lookup lowercases the name first, so a record stored under
		// another spelling could never be resolved, updated or transferred.
		if err := ValidateName(entry.Record.Name); err != nil {
			return fmt.Errorf("name %q: %w", fullName, err)
		}
		if entry.Record.Name != NormalizeName(entry.Record.Name) {
			return fmt.Errorf("name %q: must be lowercase", fullName)
		}

		// The owner checks compare the stored string with the sender's
		// address string, so only that spelling (lowercase bech32) can ever
		// act as the owner.
		owner, err := sdk.AccAddressFromBech32(entry.Record.Owner)
		if err != nil {
			return fmt.Errorf("name %q: invalid owner %q: %w", fullName, entry.Record.Owner, err)
		}
		if owner.String() != entry.Record.Owner {
			return fmt.Errorf("name %q: owner %q is not in its canonical form %q", fullName, entry.Record.Owner, owner.String())
		}
		nameOwners[fullName] = entry.Record.Owner

		// The DNS record key holds 16 bits of the record type and one record
		// per type.
		dnsTypes := make(map[uint32]bool, len(entry.DnsRecords))
		for _, dns := range entry.DnsRecords {
			if dns.RecordType > MaxDNSRecordType {
				return fmt.Errorf("name %q: DNS record type %d is above the maximum of %d", fullName, dns.RecordType, MaxDNSRecordType)
			}
			if dnsTypes[dns.RecordType] {
				return fmt.Errorf("name %q: duplicate DNS record type %d", fullName, dns.RecordType)
			}
			dnsTypes[dns.RecordType] = true
		}

		for _, identity := range entry.LinkedIdentities {
			// Keyed like the reverse index, so two addresses that would
			// share its entry are caught too.
			reverseKey := string(LinkedIdentityReverseKey(identity.Address))
			if holder, taken := identityNames[reverseKey]; taken {
				return fmt.Errorf("name %q: identity address %q is already linked to %s", fullName, identity.Address, holder)
			}
			identityNames[reverseKey] = fullName

			// A revoked identity is not in the RLN roster: the import
			// drops its commitment.
			if identity.IsRevoked() || identity.RlnCommitment == "" {
				continue
			}
			if err := ValidateRlnCommitment(identity.RlnCommitment); err != nil {
				return fmt.Errorf("name %q: identity %q: %w", fullName, identity.Address, err)
			}
			if holder, taken := commitmentHolders[identity.RlnCommitment]; taken {
				return fmt.Errorf("name %q: identity %q: RLN commitment is already held by %s", fullName, identity.Address, holder)
			}
			commitmentHolders[identity.RlnCommitment] = fmt.Sprintf("identity %q of %s", identity.Address, fullName)
		}
	}

	// A primary name must be a name its owner owns, and an owner has one
	// entry. The entry key holds 20 address bytes.
	primaryOwners := make(map[string]bool)
	for _, primary := range gs.PrimaryNames {
		fullName := primary.Name + "." + primary.Tld
		owner, err := sdk.AccAddressFromBech32(primary.Owner)
		if err != nil {
			return fmt.Errorf("primary name %q: invalid owner %q: %w", fullName, primary.Owner, err)
		}
		if err := ValidateOwnerAddress(owner); err != nil {
			return fmt.Errorf("primary name %q: owner %q: %w", fullName, primary.Owner, err)
		}
		if primaryOwners[string(owner)] {
			return fmt.Errorf("primary name %q: owner %q has more than one primary name", fullName, primary.Owner)
		}
		primaryOwners[string(owner)] = true

		nameOwner, found := nameOwners[fullName]
		if !found {
			return fmt.Errorf("primary name %q of %s is not a registered name", fullName, primary.Owner)
		}
		if nameOwner != primary.Owner {
			return fmt.Errorf("primary name %q of %s is owned by %s", fullName, primary.Owner, nameOwner)
		}
	}

	if _, err := ParseFeesBurned(gs.TotalFeesBurned); err != nil {
		return fmt.Errorf("total_fees_burned: %w", err)
	}
	burnedTLDs := make(map[string]bool)
	for _, burned := range gs.TldFeesBurned {
		if !tldMap[burned.Tld] {
			return fmt.Errorf("burned fees reference non-existent TLD %q", burned.Tld)
		}
		if burnedTLDs[burned.Tld] {
			return fmt.Errorf("duplicate burned fees for TLD %q", burned.Tld)
		}
		burnedTLDs[burned.Tld] = true
		if _, err := ParseFeesBurned(burned.Amount); err != nil {
			return fmt.Errorf("burned fees of TLD %q: %w", burned.Tld, err)
		}
	}

	// A removed identity has no record, only its reverse index entry, which
	// no linked identity and no other removed identity may share.
	for _, removed := range gs.RemovedIdentities {
		fullName := removed.Name + "." + removed.Tld
		if removed.Address == "" {
			return fmt.Errorf("removed identity of %q has no address", fullName)
		}
		if !nameMap[fullName] {
			return fmt.Errorf("removed identity %q references non-existent name %q", removed.Address, fullName)
		}
		reverseKey := string(LinkedIdentityReverseKey(removed.Address))
		if holder, taken := identityNames[reverseKey]; taken {
			return fmt.Errorf("removed identity %q of %q: the address is already bound to %s", removed.Address, fullName, holder)
		}
		identityNames[reverseKey] = fullName
	}

	return nil
}
