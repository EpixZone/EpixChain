package keeper_test

import (
	"encoding/json"
	"strings"

	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"
)

// The identity record key and the reverse index key hold 8 bytes of
// sha256(address), so two addresses can share both keys. To find such a pair
// takes about 2^32 hashes, too long for a test, so shareKeys builds the state
// one of them sees: after `linked` is linked to alice.epix, its record and
// reverse entry are copied to the keys of `other`. With a real pair the two
// keys are one key, and the store holds exactly this from the view of
// `other`. With legacyEntry the reverse entry has no address, as written
// before v0.7.6.
func (s *IdentityLimitsTestSuite) shareKeys(linked, other string, legacyEntry bool) {
	s.Require().NoError(s.link("alice", linked, "phone"))

	store := s.ctx.KVStore(s.key)
	if legacyEntry {
		store.Set(types.LinkedIdentityReverseKey(linked), []byte(`{"tld":"epix","name":"alice"}`))
	}
	store.Set(types.LinkedIdentityKey("epix", "alice", other), store.Get(types.LinkedIdentityKey("epix", "alice", linked)))
	store.Set(types.LinkedIdentityReverseKey(other), store.Get(types.LinkedIdentityReverseKey(linked)))
}

// recordAtKeyOf returns the record stored under the key of an address,
// whatever address the record holds.
func (s *IdentityLimitsTestSuite) recordAtKeyOf(address string) types.LinkedIdentity {
	bz := s.ctx.KVStore(s.key).Get(types.LinkedIdentityKey("epix", "alice", address))
	s.Require().NotNil(bz)
	var identity types.LinkedIdentity
	s.Require().NoError(json.Unmarshal(bz, &identity))
	return identity
}

// An address that was never linked must not read another address's record
// just because the two share a key.
func (s *IdentityLimitsTestSuite) TestSharedKey_ReadsCompareTheStoredAddress() {
	linked, other := xidtestutil.TestIdentityAddress("linkeddevice"), xidtestutil.TestIdentityAddress("neverlinked")

	for _, legacyEntry := range []bool{false, true} {
		s.SetupTest()
		s.shareKeys(linked, other, legacyEntry)

		_, found := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", other)
		s.Require().False(found, "legacy entry %v: record of another address returned", legacyEntry)
		_, _, found = s.keeper.GetLinkedIdentityOwner(s.ctx, other)
		s.Require().False(found, "legacy entry %v: reverse entry of another address returned", legacyEntry)
		res, err := s.keeper.ReverseResolveByIdentity(s.ctx, &types.QueryReverseResolveByIdentityRequest{Address: other})
		s.Require().NoError(err)
		s.Require().Nil(res.NameRecord)
		s.Require().Nil(res.Identity)

		// The linked address still reads as before.
		identity, found := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", linked)
		s.Require().True(found)
		s.Require().Equal(linked, identity.Address)
		tld, name, found := s.keeper.GetLinkedIdentityOwner(s.ctx, linked)
		s.Require().True(found)
		s.Require().Equal("epix", tld)
		s.Require().Equal("alice", name)
		res, err = s.keeper.ReverseResolveByIdentity(s.ctx, &types.QueryReverseResolveByIdentityRequest{Address: linked})
		s.Require().NoError(err)
		s.Require().NotNil(res.Identity)
		s.Require().Equal(linked, res.Identity.Address)
	}
}

// A write through the other address must not replace, revoke, remove or
// change the record of the linked address.
func (s *IdentityLimitsTestSuite) TestSharedKey_WritesDoNotTouchAnotherAddressRecord() {
	linked, other := xidtestutil.TestIdentityAddress("linkeddevice"), xidtestutil.TestIdentityAddress("neverlinked")
	commitment := strings.Repeat("0", 63) + "5"

	for _, legacyEntry := range []bool{false, true} {
		s.SetupTest()
		s.shareKeys(linked, other, legacyEntry)

		// Linking it to the same name used to overwrite the record.
		err := s.link("alice", other, "laptop")
		s.Require().ErrorIs(err, types.ErrIdentityAlreadyLinked, "legacy entry %v", legacyEntry)
		// And it still cannot go to another name.
		s.Require().ErrorIs(s.link("bob", other, "laptop"), types.ErrIdentityAlreadyLinked)

		// Unlinking it used to revoke the record of the linked address.
		_, err = s.keeper.UnlinkIdentity(s.ctx, &types.MsgUnlinkIdentity{Owner: s.alice.String(), Name: "alice", Tld: "epix", Address: other})
		s.Require().ErrorIs(err, types.ErrIdentityNotFound)
		s.Require().ErrorIs(s.keeper.RevokeLinkedIdentityEntry(s.ctx, "epix", "alice", other), types.ErrIdentityNotFound)

		_, err = s.keeper.SetRlnCommitment(s.ctx, &types.MsgSetRlnCommitment{
			Owner: s.alice.String(), Name: "alice", Tld: "epix", Address: other, Commitment: commitment,
		})
		s.Require().ErrorIs(err, types.ErrIdentityNotFound)
		s.Require().ErrorIs(s.remove(s.alice, "alice", "epix", other), types.ErrIdentityNotFound)

		record := s.recordAtKeyOf(other)
		s.Require().Equal(linked, record.Address)
		s.Require().Equal("phone", record.Label)
		s.Require().True(record.Active)
		s.Require().Empty(record.RlnCommitment)
		// The original and the copy shareKeys made, nothing else.
		s.Require().Equal(2, s.keeper.CountLinkedIdentities(s.ctx, "epix", "alice"))
	}
}

// Once a record is removed, the reverse entry is all that is left of the
// address. It names the address, also when the entry was written before
// v0.7.6, so another address with the same key cannot take it over.
func (s *IdentityLimitsTestSuite) TestSharedKey_RemovedAddressKeepsItsEntry() {
	removed, other := xidtestutil.TestIdentityAddress("removeddevice"), xidtestutil.TestIdentityAddress("neverlinked")

	for _, legacyEntry := range []bool{false, true} {
		s.SetupTest()
		s.Require().NoError(s.link("alice", removed, "phone"))
		store := s.ctx.KVStore(s.key)
		if legacyEntry {
			store.Set(types.LinkedIdentityReverseKey(removed), []byte(`{"tld":"epix","name":"alice"}`))
		}
		s.unlink(removed)
		s.Require().NoError(s.remove(s.alice, "alice", "epix", removed))

		var entry struct{ Tld, Name, Address string }
		s.Require().NoError(json.Unmarshal(store.Get(types.LinkedIdentityReverseKey(removed)), &entry))
		s.Require().Equal(removed, entry.Address, "legacy entry %v", legacyEntry)
		s.Require().Equal("alice", entry.Name)

		// What an address sharing the key sees.
		store.Set(types.LinkedIdentityReverseKey(other), store.Get(types.LinkedIdentityReverseKey(removed)))
		_, _, found := s.keeper.GetLinkedIdentityOwner(s.ctx, other)
		s.Require().False(found)
		s.Require().ErrorIs(s.link("alice", other, "laptop"), types.ErrIdentityAlreadyLinked)
		s.Require().ErrorIs(s.link("bob", other, "laptop"), types.ErrIdentityAlreadyLinked)

		// The removed address is still bound to its name and can come back.
		_, name, found := s.keeper.GetLinkedIdentityOwner(s.ctx, removed)
		s.Require().True(found)
		s.Require().Equal("alice", name)
		s.Require().ErrorIs(s.link("bob", removed, "phone"), types.ErrIdentityAlreadyLinked)
		s.Require().NoError(s.link("alice", removed, "phone again"))
	}
}

// Before v0.7.6 the precompile stored an address with bytes that are not
// valid UTF-8 under the key of the raw bytes, while the record got U+FFFD in
// their place. Comparing the stored address must not lock such a record: the
// owner can still unlink and remove it with the address it was linked with.
func (s *IdentityLimitsTestSuite) TestSharedKey_OldRecordWithRewrittenAddressCanBeCleanedUp() {
	const raw = "epix1x\xff\xfe"
	const rewritten = "epix1x��"

	store := s.ctx.KVStore(s.key)
	bz, err := json.Marshal(types.LinkedIdentity{Address: raw, Label: "old", AddedAt: 5, Active: true})
	s.Require().NoError(err)
	store.Set(types.LinkedIdentityKey("epix", "alice", raw), bz)
	store.Set(types.LinkedIdentityReverseKey(raw), []byte(`{"tld":"epix","name":"alice"}`))
	s.Require().Equal(rewritten, s.recordAtKeyOf(raw).Address)

	identity, found := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", raw)
	s.Require().True(found)
	s.Require().Equal(rewritten, identity.Address)
	_, name, found := s.keeper.GetLinkedIdentityOwner(s.ctx, raw)
	s.Require().True(found)
	s.Require().Equal("alice", name)

	s.unlink(raw)
	s.Require().False(s.recordAtKeyOf(raw).Active)
	s.Require().NoError(s.remove(s.alice, "alice", "epix", raw))
	s.Require().Zero(s.keeper.CountLinkedIdentities(s.ctx, "epix", "alice"))
}
