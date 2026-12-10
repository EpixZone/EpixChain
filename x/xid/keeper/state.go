package keeper

import (
	"encoding/binary"
	"encoding/json"
	"unicode/utf8"

	"github.com/cosmos/evm/x/xid/types"

	"cosmossdk.io/math"

	prefix "github.com/cosmos/cosmos-sdk/store/v2/prefix"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/query"
)

// ---------------------------------------------------------------------------
// Name Records
// ---------------------------------------------------------------------------

// SetNameRecord stores a name record
func (k Keeper) SetNameRecord(ctx sdk.Context, record types.NameRecord) {
	store := ctx.KVStore(k.storeKey)
	bz, _ := json.Marshal(record)
	store.Set(types.NameRecordKey(record.Tld, record.Name), bz)
}

// GetNameRecord retrieves a name record
func (k Keeper) GetNameRecord(ctx sdk.Context, tld, name string) (types.NameRecord, bool) {
	store := ctx.KVStore(k.storeKey)
	bz := store.Get(types.NameRecordKey(tld, name))
	if bz == nil {
		return types.NameRecord{}, false
	}

	var record types.NameRecord
	if err := json.Unmarshal(bz, &record); err != nil {
		return types.NameRecord{}, false
	}
	return record, true
}

// HasNameRecord checks if a name is already registered
func (k Keeper) HasNameRecord(ctx sdk.Context, tld, name string) bool {
	store := ctx.KVStore(k.storeKey)
	return store.Has(types.NameRecordKey(tld, name))
}

// IterateNameRecords iterates over all name records
func (k Keeper) IterateNameRecords(ctx sdk.Context, cb func(record types.NameRecord) bool) {
	store := ctx.KVStore(k.storeKey)
	iterator := storetypes.KVStorePrefixIterator(store, types.KeyPrefixNameRecord)
	defer iterator.Close()

	for ; iterator.Valid(); iterator.Next() {
		var record types.NameRecord
		if err := json.Unmarshal(iterator.Value(), &record); err != nil {
			continue
		}
		if cb(record) {
			break
		}
	}
}

// GetAllNamesPaginated returns a paginated list of all name records.
func (k Keeper) GetAllNamesPaginated(ctx sdk.Context, pageReq *query.PageRequest) ([]types.NameRecord, *query.PageResponse, error) {
	store := prefix.NewStore(ctx.KVStore(k.storeKey), types.KeyPrefixNameRecord)

	var records []types.NameRecord
	pageRes, err := query.Paginate(store, pageReq, func(_, value []byte) error {
		var record types.NameRecord
		if err := json.Unmarshal(value, &record); err != nil {
			return nil // skip malformed entries
		}
		records = append(records, record)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	return records, pageRes, nil
}

// ---------------------------------------------------------------------------
// Owner Index
// ---------------------------------------------------------------------------

// SetOwnerIndex adds an entry to the owner index
func (k Keeper) SetOwnerIndex(ctx sdk.Context, owner sdk.AccAddress, tld, name string) {
	store := ctx.KVStore(k.storeKey)
	store.Set(types.OwnerIndexKey(owner.Bytes(), tld, name), []byte{1})
}

// DeleteOwnerIndex removes an entry from the owner index
func (k Keeper) DeleteOwnerIndex(ctx sdk.Context, owner sdk.AccAddress, tld, name string) {
	store := ctx.KVStore(k.storeKey)
	store.Delete(types.OwnerIndexKey(owner.Bytes(), tld, name))
}

// GetNamesByOwnerAddr returns all name records owned by an address
func (k Keeper) GetNamesByOwnerAddr(ctx sdk.Context, owner sdk.AccAddress) []types.NameRecord {
	store := ctx.KVStore(k.storeKey)
	prefix := types.OwnerIndexPrefix(owner.Bytes())
	iterator := storetypes.KVStorePrefixIterator(store, prefix)
	defer iterator.Close()

	var records []types.NameRecord
	for ; iterator.Valid(); iterator.Next() {
		// KVStorePrefixIterator returns full keys (not stripped).
		// Full key: [prefixByte][owner 20 bytes][len(tld)][tld][name]
		// Skip past the prefix to get [len(tld)][tld][name]
		tld, name, ok := splitOwnerIndexKey(iterator.Key()[len(prefix):])
		if !ok {
			continue
		}

		// The index key holds 20 bytes of the owner. Compare the full
		// owner, so an address of another length that shares those bytes
		// does not get this account's names, or the other way round.
		record, found := k.GetNameRecord(ctx, tld, name)
		if found && record.Owner == owner.String() {
			records = append(records, record)
		}
	}

	return records
}

// GetFirstNameByOwnerAddr returns the first name record in an address's
// owner index, the one GetNamesByOwnerAddr lists first, without loading the
// rest.
func (k Keeper) GetFirstNameByOwnerAddr(ctx sdk.Context, owner sdk.AccAddress) (types.NameRecord, bool) {
	store := ctx.KVStore(k.storeKey)
	prefix := types.OwnerIndexPrefix(owner.Bytes())
	iterator := storetypes.KVStorePrefixIterator(store, prefix)
	defer iterator.Close()

	for ; iterator.Valid(); iterator.Next() {
		tld, name, ok := splitOwnerIndexKey(iterator.Key()[len(prefix):])
		if !ok {
			continue
		}
		// The owner is compared for the same reason as in GetNamesByOwnerAddr.
		if record, found := k.GetNameRecord(ctx, tld, name); found && record.Owner == owner.String() {
			return record, true
		}
	}
	return types.NameRecord{}, false
}

// splitOwnerIndexKey reads the tld and name from an owner index key with the
// [prefixByte][owner 20 bytes] part removed: [len(tld)][tld][name].
func splitOwnerIndexKey(remaining []byte) (tld, name string, ok bool) {
	if len(remaining) < 1 {
		return "", "", false
	}
	tldLen := int(remaining[0])
	if len(remaining) < 1+tldLen {
		return "", "", false
	}
	return string(remaining[1 : 1+tldLen]), string(remaining[1+tldLen:]), true
}

// ---------------------------------------------------------------------------
// Owner Count (O(1) counter per owner)
// ---------------------------------------------------------------------------

// GetOwnerCount returns the number of names owned by an address.
func (k Keeper) GetOwnerCount(ctx sdk.Context, owner sdk.AccAddress) uint64 {
	store := ctx.KVStore(k.storeKey)
	bz := store.Get(types.OwnerCountKey(owner.Bytes()))
	if bz == nil {
		return 0
	}
	return binary.BigEndian.Uint64(bz)
}

// SetOwnerCount sets the name count for an owner.
func (k Keeper) SetOwnerCount(ctx sdk.Context, owner sdk.AccAddress, count uint64) {
	store := ctx.KVStore(k.storeKey)
	bz := make([]byte, 8)
	binary.BigEndian.PutUint64(bz, count)
	store.Set(types.OwnerCountKey(owner.Bytes()), bz)
}

// IncrementOwnerCount atomically increments the owner's name count by 1.
func (k Keeper) IncrementOwnerCount(ctx sdk.Context, owner sdk.AccAddress) {
	k.SetOwnerCount(ctx, owner, k.GetOwnerCount(ctx, owner)+1)
}

// DecrementOwnerCount atomically decrements the owner's name count by 1.
// Returns an error if the count is already zero, indicating a state inconsistency.
func (k Keeper) DecrementOwnerCount(ctx sdk.Context, owner sdk.AccAddress) error {
	count := k.GetOwnerCount(ctx, owner)
	if count == 0 {
		return types.ErrOwnerCountUnderflow.Wrapf("owner %s count is already 0", owner)
	}
	k.SetOwnerCount(ctx, owner, count-1)
	return nil
}

// ---------------------------------------------------------------------------
// Global Name Count (O(1) counter for total registered names)
// ---------------------------------------------------------------------------

// GetGlobalNameCount returns the total number of registered names.
func (k Keeper) GetGlobalNameCount(ctx sdk.Context) uint64 {
	store := ctx.KVStore(k.storeKey)
	bz := store.Get(types.KeyGlobalNameCount)
	if bz == nil {
		return 0
	}
	return binary.BigEndian.Uint64(bz)
}

// SetGlobalNameCount sets the total registered name count.
func (k Keeper) SetGlobalNameCount(ctx sdk.Context, count uint64) {
	store := ctx.KVStore(k.storeKey)
	bz := make([]byte, 8)
	binary.BigEndian.PutUint64(bz, count)
	store.Set(types.KeyGlobalNameCount, bz)
}

// IncrementGlobalNameCount atomically increments the global name count by 1.
func (k Keeper) IncrementGlobalNameCount(ctx sdk.Context) {
	k.SetGlobalNameCount(ctx, k.GetGlobalNameCount(ctx)+1)
}

// ---------------------------------------------------------------------------
// TLD Name Count (O(1) counter per TLD)
// ---------------------------------------------------------------------------

// GetTLDNameCount returns the number of names registered under a TLD.
func (k Keeper) GetTLDNameCount(ctx sdk.Context, tld string) uint64 {
	store := ctx.KVStore(k.storeKey)
	bz := store.Get(types.TLDNameCountKey(tld))
	if bz == nil {
		return 0
	}
	return binary.BigEndian.Uint64(bz)
}

// SetTLDNameCount sets the name count for a TLD.
func (k Keeper) SetTLDNameCount(ctx sdk.Context, tld string, count uint64) {
	store := ctx.KVStore(k.storeKey)
	bz := make([]byte, 8)
	binary.BigEndian.PutUint64(bz, count)
	store.Set(types.TLDNameCountKey(tld), bz)
}

// IncrementTLDNameCount atomically increments a TLD's name count by 1.
func (k Keeper) IncrementTLDNameCount(ctx sdk.Context, tld string) {
	k.SetTLDNameCount(ctx, tld, k.GetTLDNameCount(ctx, tld)+1)
}

// ---------------------------------------------------------------------------
// Fee Burn Accumulators (O(1) totals stored as JSON math.Int)
// ---------------------------------------------------------------------------

// GetGlobalFeesBurned returns the total fees burned across all registrations.
func (k Keeper) GetGlobalFeesBurned(ctx sdk.Context) math.Int {
	store := ctx.KVStore(k.storeKey)
	bz := store.Get(types.KeyGlobalFeesBurned)
	if bz == nil {
		return math.ZeroInt()
	}
	var v math.Int
	if err := json.Unmarshal(bz, &v); err != nil {
		return math.ZeroInt()
	}
	return v
}

// AddGlobalFeesBurned adds an amount to the global fees burned total.
func (k Keeper) AddGlobalFeesBurned(ctx sdk.Context, amount math.Int) {
	current := k.GetGlobalFeesBurned(ctx)
	store := ctx.KVStore(k.storeKey)
	bz, _ := json.Marshal(current.Add(amount))
	store.Set(types.KeyGlobalFeesBurned, bz)
}

// GetTLDFeesBurned returns the total fees burned for a specific TLD.
func (k Keeper) GetTLDFeesBurned(ctx sdk.Context, tld string) math.Int {
	store := ctx.KVStore(k.storeKey)
	bz := store.Get(types.TLDFeesBurnedKey(tld))
	if bz == nil {
		return math.ZeroInt()
	}
	var v math.Int
	if err := json.Unmarshal(bz, &v); err != nil {
		return math.ZeroInt()
	}
	return v
}

// AddTLDFeesBurned adds an amount to a TLD's fees burned total.
func (k Keeper) AddTLDFeesBurned(ctx sdk.Context, tld string, amount math.Int) {
	current := k.GetTLDFeesBurned(ctx, tld)
	store := ctx.KVStore(k.storeKey)
	bz, _ := json.Marshal(current.Add(amount))
	store.Set(types.TLDFeesBurnedKey(tld), bz)
}

// GetNamesByOwnerPaginated returns a paginated list of name records owned by an address.
func (k Keeper) GetNamesByOwnerPaginated(ctx sdk.Context, owner sdk.AccAddress, pageReq *query.PageRequest) ([]types.NameRecord, *query.PageResponse, error) {
	ownerPrefix := types.OwnerIndexPrefix(owner.Bytes())
	store := prefix.NewStore(ctx.KVStore(k.storeKey), ownerPrefix)

	var records []types.NameRecord
	pageRes, err := query.Paginate(store, pageReq, func(key, _ []byte) error {
		// key is [len(tld)][tld][name] (prefix already stripped)
		if len(key) < 1 {
			return nil
		}
		tldLen := int(key[0])
		if len(key) < 1+tldLen {
			return nil
		}
		tld := string(key[1 : 1+tldLen])
		name := string(key[1+tldLen:])

		// The owner is compared for the same reason as in GetNamesByOwnerAddr.
		record, found := k.GetNameRecord(ctx, tld, name)
		if found && record.Owner == owner.String() {
			records = append(records, record)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	return records, pageRes, nil
}

// ---------------------------------------------------------------------------
// Profiles
// ---------------------------------------------------------------------------

// SetProfileRecord stores a profile for a name
func (k Keeper) SetProfileRecord(ctx sdk.Context, tld, name string, profile types.Profile) {
	store := ctx.KVStore(k.storeKey)
	bz, _ := json.Marshal(profile)
	store.Set(types.ProfileKey(tld, name), bz)
}

// GetProfileRecord retrieves the profile for a name
func (k Keeper) GetProfileRecord(ctx sdk.Context, tld, name string) (types.Profile, bool) {
	store := ctx.KVStore(k.storeKey)
	bz := store.Get(types.ProfileKey(tld, name))
	if bz == nil {
		return types.Profile{}, false
	}

	var profile types.Profile
	if err := json.Unmarshal(bz, &profile); err != nil {
		return types.Profile{}, false
	}
	return profile, true
}

// DeleteProfile removes a profile from the store
func (k Keeper) DeleteProfile(ctx sdk.Context, tld, name string) {
	store := ctx.KVStore(k.storeKey)
	store.Delete(types.ProfileKey(tld, name))
}

// ---------------------------------------------------------------------------
// DNS Records
// ---------------------------------------------------------------------------

// SetDNSRecordEntry stores a DNS record for a name
func (k Keeper) SetDNSRecordEntry(ctx sdk.Context, tld, name string, record types.DNSRecord) {
	store := ctx.KVStore(k.storeKey)
	bz, _ := json.Marshal(record)
	store.Set(types.DNSRecordKey(tld, name, record.RecordType), bz)
}

// GetDNSRecordEntry retrieves a specific DNS record
func (k Keeper) GetDNSRecordEntry(ctx sdk.Context, tld, name string, recordType uint32) (types.DNSRecord, bool) {
	store := ctx.KVStore(k.storeKey)
	bz := store.Get(types.DNSRecordKey(tld, name, recordType))
	if bz == nil {
		return types.DNSRecord{}, false
	}

	var record types.DNSRecord
	if err := json.Unmarshal(bz, &record); err != nil {
		return types.DNSRecord{}, false
	}
	return record, true
}

// DeleteDNSRecordEntry removes a DNS record from the store
func (k Keeper) DeleteDNSRecordEntry(ctx sdk.Context, tld, name string, recordType uint32) {
	store := ctx.KVStore(k.storeKey)
	store.Delete(types.DNSRecordKey(tld, name, recordType))
}

// GetAllDNSRecords returns all DNS records for a name
func (k Keeper) GetAllDNSRecords(ctx sdk.Context, tld, name string) []types.DNSRecord {
	store := ctx.KVStore(k.storeKey)
	prefix := types.DNSRecordPrefix(tld, name)
	iterator := storetypes.KVStorePrefixIterator(store, prefix)
	defer iterator.Close()

	var records []types.DNSRecord
	for ; iterator.Valid(); iterator.Next() {
		var record types.DNSRecord
		if err := json.Unmarshal(iterator.Value(), &record); err != nil {
			continue
		}
		records = append(records, record)
	}
	return records
}

// ---------------------------------------------------------------------------
// Linked Identities
// ---------------------------------------------------------------------------

// identityReverseEntry is the value stored in the identity address reverse
// index. Address is the identity address the entry belongs to; entries
// written before v0.7.6 do not have it.
type identityReverseEntry struct {
	Tld     string `json:"tld"`
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
}

// The linked identity record key and the reverse index key hold only 8 bytes
// of sha256(address), so two different addresses can share a key. The keys
// are not changed (that would need a store migration). Instead every read
// compares the address stored in the value with the address asked for, and a
// write is refused when the key already holds another address's value.

// storedText returns s as it reads back from the store. Records are stored as
// JSON, whose encoder replaces each byte that is not valid UTF-8 with U+FFFD.
// New records only take valid UTF-8, but a binary before v0.7.6 took any
// bytes through the precompile. Such a record must still be found by the
// address it was linked with, so that it can be unlinked and removed.
func storedText(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	bz, _ := json.Marshal(s)
	var stored string
	_ = json.Unmarshal(bz, &stored)
	return stored
}

// SetLinkedIdentityEntry stores a linked identity for a name.
// Returns ErrIdentityAlreadyLinked if the identity address is linked to a different xID,
// and ErrTooManyLinkedIdentities if the address is new to the name and the name
// already holds MaxLinkedIdentitiesPerName records.
//
// The record is replaced as a whole, RLN commitment included: linking an
// address again without a commitment releases the one it held. A change of
// the commitment is reported with xid_rln_commitment_set.
func (k Keeper) SetLinkedIdentityEntry(ctx sdk.Context, tld, name string, identity types.LinkedIdentity) error {
	// The record key is built from the address, so the checks must hold for
	// every caller, not only those that ran the message's ValidateBasic.
	if err := types.ValidateLinkedIdentityFields(identity.Address, identity.Label); err != nil {
		return err
	}

	store := ctx.KVStore(k.storeKey)

	// Check the reverse index: is this identity address already linked to another name?
	// The entry stays after the record is removed, so a removed address can
	// only ever be linked to this name again.
	revKey := types.LinkedIdentityReverseKey(identity.Address)
	if bz := store.Get(revKey); bz != nil {
		var existing identityReverseEntry
		if err := json.Unmarshal(bz, &existing); err == nil {
			// Allow re-adding to the same name (label update), reject if linked elsewhere
			if existing.Tld != tld || existing.Name != name {
				return types.ErrIdentityAlreadyLinked.Wrapf(
					"address %s is already linked to %s.%s", identity.Address, existing.Name, existing.Tld,
				)
			}
			// The entry belongs to another address with the same key.
			if existing.Address != "" && existing.Address != identity.Address {
				return types.ErrIdentityAlreadyLinked.Wrapf(
					"address %s shares its index entry with %s, which is bound to %s.%s",
					identity.Address, existing.Address, existing.Name, existing.Tld,
				)
			}
		}
	}

	// A new record counts against the cap. Re-linking an address the name
	// already has a record for (a label update, or re-activating a revoked
	// identity) replaces that record, so it is allowed at the cap. A record
	// of another address under the same key is never replaced.
	if bz := store.Get(types.LinkedIdentityKey(tld, name, identity.Address)); bz != nil {
		var existing types.LinkedIdentity
		if err := json.Unmarshal(bz, &existing); err == nil && existing.Address != identity.Address {
			return types.ErrIdentityAlreadyLinked.Wrapf(
				"address %s shares its record key with %s, which is linked to %s.%s",
				identity.Address, existing.Address, name, tld,
			)
		}
	} else {
		if count := k.CountLinkedIdentities(ctx, tld, name); count >= types.MaxLinkedIdentitiesPerName {
			return types.ErrTooManyLinkedIdentities.Wrapf(
				"%s.%s has %d identity records, the maximum is %d; remove a revoked identity first",
				name, tld, count, types.MaxLinkedIdentitiesPerName,
			)
		}
	}

	if err := types.ValidateRlnCommitment(identity.RlnCommitment); err != nil {
		return err
	}
	previousCommitment, err := k.claimRlnCommitment(ctx, tld, name, identity.Address, identity.RlnCommitment)
	if err != nil {
		return err
	}

	identity.AddedAt = uint64(ctx.BlockHeight()) //nolint:gosec // G115
	identity.Active = true
	identity.RevokedAt = 0
	identity.RevokedAtTime = 0
	bz, _ := json.Marshal(identity)
	store.Set(types.LinkedIdentityKey(tld, name, identity.Address), bz)

	// Write the reverse index
	revBz, _ := json.Marshal(identityReverseEntry{Tld: tld, Name: name, Address: identity.Address})
	store.Set(revKey, revBz)

	if identity.RlnCommitment != previousCommitment {
		emitRlnCommitmentSet(ctx, tld, name, identity.Address, identity.RlnCommitment, previousCommitment)
	}

	return nil
}

// ImportLinkedIdentityEntry writes a linked identity from genesis as it was
// exported: a revoked identity stays revoked and AddedAt is kept. Unlike
// SetLinkedIdentityEntry it does not check the per-name cap, so a name that
// was above the cap keeps its records (it still cannot add new ones). An
// entry with Active unset and no revocation height is read as active, which
// is how hand-written genesis files have always been imported.
func (k Keeper) ImportLinkedIdentityEntry(ctx sdk.Context, tld, name string, identity types.LinkedIdentity) error {
	store := ctx.KVStore(k.storeKey)

	revKey := types.LinkedIdentityReverseKey(identity.Address)
	if bz := store.Get(revKey); bz != nil {
		var existing identityReverseEntry
		if err := json.Unmarshal(bz, &existing); err == nil {
			if existing.Tld != tld || existing.Name != name {
				return types.ErrIdentityAlreadyLinked.Wrapf(
					"address %s is already linked to %s.%s", identity.Address, existing.Name, existing.Tld,
				)
			}
			if existing.Address != "" && existing.Address != identity.Address {
				return types.ErrIdentityAlreadyLinked.Wrapf(
					"address %s shares its index entry with %s, which is bound to %s.%s",
					identity.Address, existing.Address, existing.Name, existing.Tld,
				)
			}
		}
	}
	if bz := store.Get(types.LinkedIdentityKey(tld, name, identity.Address)); bz != nil {
		var existing types.LinkedIdentity
		if err := json.Unmarshal(bz, &existing); err == nil && existing.Address != identity.Address {
			return types.ErrIdentityAlreadyLinked.Wrapf(
				"address %s shares its record key with %s, which is linked to %s.%s",
				identity.Address, existing.Address, name, tld,
			)
		}
	}

	if identity.IsRevoked() {
		// A revoked identity is not in the RLN roster.
		identity.RlnCommitment = ""
	} else {
		identity.Active = true
		identity.RevokedAt = 0
		identity.RevokedAtTime = 0
		if err := types.ValidateRlnCommitment(identity.RlnCommitment); err != nil {
			return err
		}
		if _, err := k.claimRlnCommitment(ctx, tld, name, identity.Address, identity.RlnCommitment); err != nil {
			return err
		}
	}
	if identity.AddedAt == 0 {
		identity.AddedAt = uint64(ctx.BlockHeight()) //nolint:gosec // G115
	}

	bz, _ := json.Marshal(identity)
	store.Set(types.LinkedIdentityKey(tld, name, identity.Address), bz)
	revBz, _ := json.Marshal(identityReverseEntry{Tld: tld, Name: name, Address: identity.Address})
	store.Set(revKey, revBz)
	return nil
}

// GetLinkedIdentityEntry retrieves a specific linked identity by address. A
// record of another address that shares the key is not returned.
func (k Keeper) GetLinkedIdentityEntry(ctx sdk.Context, tld, name, address string) (types.LinkedIdentity, bool) {
	store := ctx.KVStore(k.storeKey)
	bz := store.Get(types.LinkedIdentityKey(tld, name, address))
	if bz == nil {
		return types.LinkedIdentity{}, false
	}

	var identity types.LinkedIdentity
	if err := json.Unmarshal(bz, &identity); err != nil {
		return types.LinkedIdentity{}, false
	}
	if identity.Address != storedText(address) {
		return types.LinkedIdentity{}, false
	}
	return identity, true
}

// RevokeLinkedIdentityEntry marks a linked identity as revoked (inactive) without removing it from the store.
// The reverse index is preserved so the address cannot be re-used on a different xID.
func (k Keeper) RevokeLinkedIdentityEntry(ctx sdk.Context, tld, name, address string) error {
	identity, found := k.GetLinkedIdentityEntry(ctx, tld, name, address)
	if !found {
		return types.ErrIdentityNotFound.Wrapf("identity %s not found for %s.%s", address, name, tld)
	}
	k.revokeLinkedIdentityAt(ctx, tld, name, types.LinkedIdentityKey(tld, name, address), identity)
	return nil
}

// revokeLinkedIdentityAt marks the identity record of (tld, name) stored
// under key as revoked and releases its RLN commitment, which it reports with
// xid_rln_commitment_set.
func (k Keeper) revokeLinkedIdentityAt(ctx sdk.Context, tld, name string, key []byte, identity types.LinkedIdentity) {
	store := ctx.KVStore(k.storeKey)

	identity.Active = false
	identity.RevokedAt = uint64(ctx.BlockHeight()) //nolint:gosec // G115
	identity.RevokedAtTime = ctx.BlockTime().Unix()
	// A revoked identity leaves the RLN roster: its commitment is released.
	released := identity.RlnCommitment
	if released != "" {
		store.Delete(types.RlnCommitmentKey(released))
		identity.RlnCommitment = ""
	}

	updated, _ := json.Marshal(identity)
	store.Set(key, updated)

	if released != "" {
		emitRlnCommitmentSet(ctx, tld, name, identity.Address, "", released)
	}
}

// revokeActiveLinkedIdentities revokes every active linked identity of a
// name, as RevokeLinkedIdentityEntry does for one address, and returns the
// addresses it revoked in store order. It works on the stored records, so it
// does not depend on a record's address leading back to its key.
//
// The records are read on a separate gas meter and the transaction is charged
// once the iterator is closed, so the iterator is always closed before gas
// can run out. The scan stops as soon as it costs more than the gas that is
// left, so the unpaid work is at most one record. A transfer that succeeds
// pays the same gas as with reads charged one by one.
func (k Keeper) revokeActiveLinkedIdentities(ctx sdk.Context, tld, name string) []string {
	type activeRecord struct {
		key      []byte
		identity types.LinkedIdentity
	}
	var active []activeRecord
	scan := ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
	func() {
		iterator := storetypes.KVStorePrefixIterator(scan.KVStore(k.storeKey), types.LinkedIdentityPrefix(tld, name))
		defer iterator.Close()
		for ; iterator.Valid(); iterator.Next() {
			if scan.GasMeter().GasConsumed() > ctx.GasMeter().GasRemaining() {
				return
			}
			var identity types.LinkedIdentity
			if err := json.Unmarshal(iterator.Value(), &identity); err != nil || !identity.Active {
				continue
			}
			active = append(active, activeRecord{key: iterator.Key(), identity: identity})
		}
	}()
	ctx.GasMeter().ConsumeGas(scan.GasMeter().GasConsumed(), "xid linked identity scan")

	addresses := make([]string, 0, len(active))
	for _, record := range active {
		k.revokeLinkedIdentityAt(ctx, tld, name, record.key, record.identity)
		addresses = append(addresses, record.identity.Address)
	}
	return addresses
}

// RemoveLinkedIdentityEntry deletes a revoked linked identity record from a
// name, which frees its slot under MaxLinkedIdentitiesPerName. Only revoked
// records can be removed: unlink (revoke) an active identity first.
//
// The reverse index entry is kept, so the address can never be linked to a
// different name. The same name may link it again later as a new identity.
// The name's leaf is updated, so proofs no longer contain the record, and
// xid_identity_removed is emitted.
func (k Keeper) RemoveLinkedIdentityEntry(ctx sdk.Context, tld, name, address string) error {
	identity, found := k.GetLinkedIdentityEntry(ctx, tld, name, address)
	if !found {
		return types.ErrIdentityNotFound.Wrapf("identity %s not found for %s.%s", address, name, tld)
	}
	if identity.Active {
		return types.ErrIdentityNotRevoked.Wrapf("identity %s of %s.%s is active; unlink it before removing it", address, name, tld)
	}

	store := ctx.KVStore(k.storeKey)
	store.Delete(types.LinkedIdentityKey(tld, name, address))

	// With the record gone, the reverse index entry is the only trace of the
	// address. An entry written before v0.7.6 does not name it: add it, so the
	// entry can still be told apart from another address with the same key
	// and can be exported.
	revKey := types.LinkedIdentityReverseKey(address)
	if bz := store.Get(revKey); bz != nil {
		var entry identityReverseEntry
		if err := json.Unmarshal(bz, &entry); err == nil && entry.Address == "" {
			entry.Address = identity.Address
			revBz, _ := json.Marshal(entry)
			store.Set(revKey, revBz)
		}
	}

	// Revoking already released the RLN commitment. Release it here too in
	// case a record still carries one, but only if it points at this identity.
	if identity.RlnCommitment != "" {
		key := types.RlnCommitmentKey(identity.RlnCommitment)
		if bz := store.Get(key); bz != nil {
			var holder rlnCommitmentEntry
			if err := json.Unmarshal(bz, &holder); err == nil &&
				holder.Tld == tld && holder.Name == name && holder.Address == address {
				store.Delete(key)
			}
		}
	}

	k.UpdateDomainInTree(ctx, tld, name)

	ctx.EventManager().EmitEvent(sdk.NewEvent(
		"xid_identity_removed",
		sdk.NewAttribute("name", name+"."+tld),
		// The address as stored, which is valid UTF-8 even when the record
		// was linked before v0.7.6 with bytes that are not.
		sdk.NewAttribute("address", identity.Address),
	))
	return nil
}

// rlnCommitmentEntry is the value of an RLN commitment index entry: the
// identity that holds the commitment.
type rlnCommitmentEntry struct {
	Tld     string `json:"tld"`
	Name    string `json:"name"`
	Address string `json:"address"`
}

// claimRlnCommitment makes `commitment` the RLN commitment of the identity
// (tld, name, address): it releases the identity's previous commitment and
// refuses one another identity holds. An empty commitment only releases. It
// returns the commitment the identity held before, empty for none.
func (k Keeper) claimRlnCommitment(ctx sdk.Context, tld, name, address, commitment string) (previous string, err error) {
	store := ctx.KVStore(k.storeKey)
	if commitment != "" {
		if bz := store.Get(types.RlnCommitmentKey(commitment)); bz != nil {
			var holder rlnCommitmentEntry
			if err := json.Unmarshal(bz, &holder); err == nil &&
				(holder.Tld != tld || holder.Name != name || holder.Address != address) {
				return "", types.ErrRlnCommitmentTaken.Wrapf("held by an identity of %s.%s", holder.Name, holder.Tld)
			}
		}
	}
	if existing, found := k.GetLinkedIdentityEntry(ctx, tld, name, address); found {
		previous = existing.RlnCommitment
	}
	if previous != "" && previous != commitment {
		store.Delete(types.RlnCommitmentKey(previous))
	}
	if commitment != "" {
		bz, _ := json.Marshal(rlnCommitmentEntry{Tld: tld, Name: name, Address: address})
		store.Set(types.RlnCommitmentKey(commitment), bz)
	}
	return previous, nil
}

// SetRlnCommitmentEntry sets (or, when empty, clears) the RLN commitment of
// an active linked identity, keeping its other fields, and emits
// xid_rln_commitment_set.
func (k Keeper) SetRlnCommitmentEntry(ctx sdk.Context, tld, name, address, commitment string) error {
	if err := types.ValidateRlnCommitment(commitment); err != nil {
		return err
	}
	identity, found := k.GetLinkedIdentityEntry(ctx, tld, name, address)
	if !found || !identity.Active {
		return types.ErrIdentityNotFound.Wrapf("no active identity %s for %s.%s", address, name, tld)
	}
	previous, err := k.claimRlnCommitment(ctx, tld, name, address, commitment)
	if err != nil {
		return err
	}
	identity.RlnCommitment = commitment
	bz, _ := json.Marshal(identity)
	ctx.KVStore(k.storeKey).Set(types.LinkedIdentityKey(tld, name, address), bz)

	emitRlnCommitmentSet(ctx, tld, name, address, commitment, previous)
	return nil
}

// IterateRlnRoster calls cb for every roster entry in commitment order until
// cb returns true.
func (k Keeper) IterateRlnRoster(ctx sdk.Context, cb func(types.RlnRosterEntry) bool) {
	store := ctx.KVStore(k.storeKey)
	iterator := storetypes.KVStorePrefixIterator(store, types.RlnCommitmentPrefix())
	defer iterator.Close()
	for ; iterator.Valid(); iterator.Next() {
		var holder rlnCommitmentEntry
		if err := json.Unmarshal(iterator.Value(), &holder); err != nil {
			continue
		}
		entry := types.RlnRosterEntry{
			Commitment: string(iterator.Key()[1:]),
			Name:       holder.Name,
			Tld:        holder.Tld,
			Address:    holder.Address,
		}
		if cb(entry) {
			return
		}
	}
}

// GetLinkedIdentityOwner returns the tld and name that an identity address is
// linked to. An entry of another address that shares the key is not returned.
func (k Keeper) GetLinkedIdentityOwner(ctx sdk.Context, address string) (tld, name string, found bool) {
	store := ctx.KVStore(k.storeKey)
	bz := store.Get(types.LinkedIdentityReverseKey(address))
	if bz == nil {
		return "", "", false
	}
	var entry identityReverseEntry
	if err := json.Unmarshal(bz, &entry); err != nil {
		return "", "", false
	}
	if entry.Address != "" {
		if entry.Address != storedText(address) {
			return "", "", false
		}
		return entry.Tld, entry.Name, true
	}
	// An entry written before v0.7.6 does not name its address. The identity
	// record under the same key hash does, as long as it exists.
	if bz := store.Get(types.LinkedIdentityKey(entry.Tld, entry.Name, address)); bz != nil {
		var identity types.LinkedIdentity
		if err := json.Unmarshal(bz, &identity); err == nil && identity.Address != storedText(address) {
			return "", "", false
		}
	}
	return entry.Tld, entry.Name, true
}

// IterateRemovedIdentities calls cb for every identity address whose record
// was removed from its name, in reverse index key order, until cb returns
// true. What is left of such an identity is its reverse index entry, which
// keeps the address bound to the name.
//
// An entry names its address when it was written or its identity was removed
// by v0.7.6 or later. An entry without an address is skipped: it belongs to
// an identity linked by an earlier binary whose record still exists.
func (k Keeper) IterateRemovedIdentities(ctx sdk.Context, cb func(types.RemovedIdentityEntry) bool) {
	store := ctx.KVStore(k.storeKey)
	iterator := storetypes.KVStorePrefixIterator(store, types.LinkedIdentityReversePrefix())
	defer iterator.Close()

	for ; iterator.Valid(); iterator.Next() {
		var entry identityReverseEntry
		if err := json.Unmarshal(iterator.Value(), &entry); err != nil || entry.Address == "" {
			continue
		}
		if store.Has(types.LinkedIdentityKey(entry.Tld, entry.Name, entry.Address)) {
			continue
		}
		if cb(types.RemovedIdentityEntry{Address: entry.Address, Tld: entry.Tld, Name: entry.Name}) {
			return
		}
	}
}

// ImportRemovedIdentity writes the reverse index entry of a removed identity
// from genesis, which binds the address to the name. It refuses an address
// whose entry is already taken.
func (k Keeper) ImportRemovedIdentity(ctx sdk.Context, removed types.RemovedIdentityEntry) error {
	store := ctx.KVStore(k.storeKey)
	revKey := types.LinkedIdentityReverseKey(removed.Address)
	if bz := store.Get(revKey); bz != nil {
		var existing identityReverseEntry
		_ = json.Unmarshal(bz, &existing)
		return types.ErrIdentityAlreadyLinked.Wrapf(
			"removed address %s of %s.%s: its index entry is already bound to %s.%s",
			removed.Address, removed.Name, removed.Tld, existing.Name, existing.Tld,
		)
	}
	revBz, _ := json.Marshal(identityReverseEntry{Tld: removed.Tld, Name: removed.Name, Address: removed.Address})
	store.Set(revKey, revBz)
	return nil
}

// CountLinkedIdentities returns the number of linked identity records of a
// name, active and revoked together.
func (k Keeper) CountLinkedIdentities(ctx sdk.Context, tld, name string) int {
	store := ctx.KVStore(k.storeKey)
	iterator := storetypes.KVStorePrefixIterator(store, types.LinkedIdentityPrefix(tld, name))
	defer iterator.Close()

	count := 0
	for ; iterator.Valid(); iterator.Next() {
		count++
	}
	return count
}

// GetAllLinkedIdentities returns all linked identities for a name
func (k Keeper) GetAllLinkedIdentities(ctx sdk.Context, tld, name string) []types.LinkedIdentity {
	store := ctx.KVStore(k.storeKey)
	pfx := types.LinkedIdentityPrefix(tld, name)
	iterator := storetypes.KVStorePrefixIterator(store, pfx)
	defer iterator.Close()

	var identities []types.LinkedIdentity
	for ; iterator.Valid(); iterator.Next() {
		var identity types.LinkedIdentity
		if err := json.Unmarshal(iterator.Value(), &identity); err != nil {
			continue
		}
		identities = append(identities, identity)
	}
	return identities
}

// ---------------------------------------------------------------------------
// Content Root
// ---------------------------------------------------------------------------

// SetContentRoot stores a content root for a name
func (k Keeper) SetContentRoot(ctx sdk.Context, tld, name string, root types.ContentRoot) {
	store := ctx.KVStore(k.storeKey)
	bz, _ := json.Marshal(root)
	store.Set(types.ContentRootKey(tld, name), bz)
}

// GetContentRoot retrieves the content root for a name
func (k Keeper) GetContentRoot(ctx sdk.Context, tld, name string) (types.ContentRoot, bool) {
	store := ctx.KVStore(k.storeKey)
	bz := store.Get(types.ContentRootKey(tld, name))
	if bz == nil {
		return types.ContentRoot{}, false
	}
	var root types.ContentRoot
	if err := json.Unmarshal(bz, &root); err != nil {
		return types.ContentRoot{}, false
	}
	return root, true
}

// ---------------------------------------------------------------------------
// Primary Name
// ---------------------------------------------------------------------------

type primaryNameEntry struct {
	Tld  string `json:"tld"`
	Name string `json:"name"`
}

// SetPrimaryNameEntry stores the primary name for an owner address
func (k Keeper) SetPrimaryNameEntry(ctx sdk.Context, owner sdk.AccAddress, tld, name string) {
	store := ctx.KVStore(k.storeKey)
	entry := primaryNameEntry{Tld: tld, Name: name}
	bz, _ := json.Marshal(entry)
	store.Set(types.PrimaryNameKey(owner.Bytes()), bz)
}

// GetPrimaryNameEntry retrieves the primary name for an owner address
func (k Keeper) GetPrimaryNameEntry(ctx sdk.Context, owner sdk.AccAddress) (tld, name string, found bool) {
	store := ctx.KVStore(k.storeKey)
	bz := store.Get(types.PrimaryNameKey(owner.Bytes()))
	if bz == nil {
		return "", "", false
	}
	var entry primaryNameEntry
	if err := json.Unmarshal(bz, &entry); err != nil {
		return "", "", false
	}
	return entry.Tld, entry.Name, true
}

// IteratePrimaryNames calls cb for every stored primary name entry, in owner
// address order, until cb returns true.
func (k Keeper) IteratePrimaryNames(ctx sdk.Context, cb func(owner sdk.AccAddress, tld, name string) bool) {
	store := ctx.KVStore(k.storeKey)
	pfx := types.PrimaryNamePrefix()
	iterator := storetypes.KVStorePrefixIterator(store, pfx)
	defer iterator.Close()

	for ; iterator.Valid(); iterator.Next() {
		var entry primaryNameEntry
		if err := json.Unmarshal(iterator.Value(), &entry); err != nil {
			continue
		}
		owner := sdk.AccAddress(iterator.Key()[len(pfx):])
		if cb(owner, entry.Tld, entry.Name) {
			return
		}
	}
}

// DeletePrimaryNameEntry removes the primary name mapping for an owner
func (k Keeper) DeletePrimaryNameEntry(ctx sdk.Context, owner sdk.AccAddress) {
	store := ctx.KVStore(k.storeKey)
	store.Delete(types.PrimaryNameKey(owner.Bytes()))
}

// ---------------------------------------------------------------------------
// TLD Config
// ---------------------------------------------------------------------------

// SetTLDConfig stores a TLD configuration
func (k Keeper) SetTLDConfig(ctx sdk.Context, config types.TLDConfig) {
	store := ctx.KVStore(k.storeKey)
	bz, _ := json.Marshal(config)
	store.Set(types.TLDConfigKey(config.Tld), bz)
}

// GetTLDConfig retrieves a TLD configuration
func (k Keeper) GetTLDConfig(ctx sdk.Context, tld string) (types.TLDConfig, bool) {
	store := ctx.KVStore(k.storeKey)
	bz := store.Get(types.TLDConfigKey(tld))
	if bz == nil {
		return types.TLDConfig{}, false
	}

	var config types.TLDConfig
	if err := json.Unmarshal(bz, &config); err != nil {
		return types.TLDConfig{}, false
	}
	return config, true
}

// HasTLDConfig checks if a TLD is registered
func (k Keeper) HasTLDConfig(ctx sdk.Context, tld string) bool {
	store := ctx.KVStore(k.storeKey)
	return store.Has(types.TLDConfigKey(tld))
}

// GetAllTLDs returns all registered TLD configurations
func (k Keeper) GetAllTLDs(ctx sdk.Context) []types.TLDConfig {
	store := ctx.KVStore(k.storeKey)
	iterator := storetypes.KVStorePrefixIterator(store, types.KeyPrefixTLDConfig)
	defer iterator.Close()

	var configs []types.TLDConfig
	for ; iterator.Valid(); iterator.Next() {
		var config types.TLDConfig
		if err := json.Unmarshal(iterator.Value(), &config); err != nil {
			continue
		}
		configs = append(configs, config)
	}
	return configs
}
