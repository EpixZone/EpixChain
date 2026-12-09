package keeper_test

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/cosmos/evm/x/xid/keeper"
	"github.com/cosmos/evm/x/xid/types"

	"cosmossdk.io/math"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

// IdentityLimitsTestSuite covers the per-name linked identity cap, the label
// and address size limits, and MsgRemoveIdentity.
type IdentityLimitsTestSuite struct {
	suite.Suite

	ctx    sdk.Context
	key    *storetypes.KVStoreKey
	keeper keeper.Keeper
	alice  sdk.AccAddress
	bob    sdk.AccAddress
}

func TestIdentityLimitsTestSuite(t *testing.T) {
	suite.Run(t, new(IdentityLimitsTestSuite))
}

func (s *IdentityLimitsTestSuite) SetupTest() {
	encCfg := moduletestutil.MakeTestEncodingConfig()
	s.key = storetypes.NewKVStoreKey(types.StoreKey)
	testCtx := testutil.DefaultContextWithDB(s.T(), s.key, storetypes.NewTransientStoreKey("transient_test"))
	s.ctx = testCtx.Ctx.WithBlockHeight(100)
	s.keeper = keeper.NewKeeper(encCfg.Codec, s.key, authtypes.NewModuleAddress("gov").String(), noopBank{}, nil, nil)
	s.alice = sdk.AccAddress([]byte("alice_______________"))
	s.bob = sdk.AccAddress([]byte("bob_________________"))

	s.keeper.SetTLDConfig(s.ctx, types.TLDConfig{
		Tld:        "epix",
		Enabled:    true,
		PriceTiers: []types.PriceTier{{MaxLength: 64, Price: math.NewInt(1)}},
	})
	_, err := s.keeper.RegisterName(s.ctx, &types.MsgRegisterName{Owner: s.alice.String(), Name: "alice", Tld: "epix"})
	s.Require().NoError(err)
	_, err = s.keeper.RegisterName(s.ctx, &types.MsgRegisterName{Owner: s.bob.String(), Name: "bob", Tld: "epix"})
	s.Require().NoError(err)
}

func (s *IdentityLimitsTestSuite) link(name, address, label string) error {
	owner := s.alice
	if name == "bob" {
		owner = s.bob
	}
	msg := &types.MsgLinkIdentity{Owner: owner.String(), Name: name, Tld: "epix", Identity: types.LinkedIdentity{Address: address, Label: label}}
	if err := msg.ValidateBasic(); err != nil {
		return err
	}
	_, err := s.keeper.LinkIdentity(s.ctx, msg)
	return err
}

func (s *IdentityLimitsTestSuite) unlink(address string) {
	_, err := s.keeper.UnlinkIdentity(s.ctx, &types.MsgUnlinkIdentity{Owner: s.alice.String(), Name: "alice", Tld: "epix", Address: address})
	s.Require().NoError(err)
}

func (s *IdentityLimitsTestSuite) remove(owner sdk.AccAddress, name, tld, address string) error {
	msg := &types.MsgRemoveIdentity{Owner: owner.String(), Name: name, Tld: tld, Address: address}
	if err := msg.ValidateBasic(); err != nil {
		return err
	}
	_, err := s.keeper.RemoveIdentity(s.ctx, msg)
	return err
}

func identityAddr(i int) string { return fmt.Sprintf("epix1identity%03d", i) }

// fillToCap links MaxLinkedIdentitiesPerName identities to alice.epix and
// revokes the first `revoked` of them.
func (s *IdentityLimitsTestSuite) fillToCap(revoked int) {
	for i := 0; i < types.MaxLinkedIdentitiesPerName; i++ {
		s.Require().NoError(s.link("alice", identityAddr(i), "device"), "link %d", i)
	}
	for i := 0; i < revoked; i++ {
		s.unlink(identityAddr(i))
	}
	s.Require().Equal(types.MaxLinkedIdentitiesPerName, s.keeper.CountLinkedIdentities(s.ctx, "epix", "alice"))
}

func (s *IdentityLimitsTestSuite) hasIdentity(address string) bool {
	for _, id := range s.keeper.GetAllLinkedIdentities(s.ctx, "epix", "alice") {
		if id.Address == address {
			return true
		}
	}
	return false
}

// --- Cap ------------------------------------------------------------------

func (s *IdentityLimitsTestSuite) TestCap_CountsActiveAndRevoked() {
	s.Require().Equal(32, types.MaxLinkedIdentitiesPerName)
	s.fillToCap(10)

	err := s.link("alice", "epix1onetoomany", "device")
	s.Require().ErrorIs(err, types.ErrTooManyLinkedIdentities)
	s.Require().ErrorContains(err, "too many linked identities")
	s.Require().ErrorContains(err, "the maximum is 32")
	s.Require().ErrorContains(err, "remove a revoked identity first")
	s.Require().False(s.hasIdentity("epix1onetoomany"))
	s.Require().Equal(32, s.keeper.CountLinkedIdentities(s.ctx, "epix", "alice"))

	// The rejected address was not bound to alice.epix: another name may link it.
	s.Require().NoError(s.link("bob", "epix1onetoomany", "device"))
}

func (s *IdentityLimitsTestSuite) TestCap_RelinkOfExistingRecordAllowed() {
	s.fillToCap(1)

	// Label update of an active identity.
	s.Require().NoError(s.link("alice", identityAddr(5), "renamed"))
	id, found := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", identityAddr(5))
	s.Require().True(found)
	s.Require().Equal("renamed", id.Label)

	// Re-activating a revoked identity.
	s.Require().NoError(s.link("alice", identityAddr(0), "back"))
	id, _ = s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", identityAddr(0))
	s.Require().True(id.Active)

	s.Require().Equal(32, s.keeper.CountLinkedIdentities(s.ctx, "epix", "alice"))
}

func (s *IdentityLimitsTestSuite) TestCap_RemoveFreesASlot() {
	s.fillToCap(0)
	s.Require().ErrorIs(s.link("alice", "epix1new", ""), types.ErrTooManyLinkedIdentities)

	// Every record is active: unlink one, then remove it.
	s.Require().ErrorIs(s.remove(s.alice, "alice", "epix", identityAddr(3)), types.ErrIdentityNotRevoked)
	s.unlink(identityAddr(3))
	s.Require().NoError(s.remove(s.alice, "alice", "epix", identityAddr(3)))
	s.Require().Equal(31, s.keeper.CountLinkedIdentities(s.ctx, "epix", "alice"))

	s.Require().NoError(s.link("alice", "epix1new", ""))
	s.Require().Equal(32, s.keeper.CountLinkedIdentities(s.ctx, "epix", "alice"))
	requireProvable(s.T(), s.ctx, s.keeper, "alice")
}

// --- Size limits ------------------------------------------------------------

func (s *IdentityLimitsTestSuite) TestLinkIdentity_SizeLimits() {
	msg := func(address, label string) *types.MsgLinkIdentity {
		return &types.MsgLinkIdentity{Owner: s.alice.String(), Name: "alice", Tld: "epix", Identity: types.LinkedIdentity{Address: address, Label: label}}
	}

	err := msg("epix1x", strings.Repeat("l", types.MaxIdentityLabelLength+1)).ValidateBasic()
	s.Require().ErrorIs(err, types.ErrInvalidIdentity)
	s.Require().ErrorContains(err, "identity label is too long")

	err = msg(strings.Repeat("a", types.MaxIdentityAddressLength+1), "label").ValidateBasic()
	s.Require().ErrorIs(err, types.ErrInvalidIdentity)
	s.Require().ErrorContains(err, "identity address is too long")

	// Limits are in bytes: 22 three-byte runes is 66 bytes.
	err = msg("epix1x", strings.Repeat("€", 22)).ValidateBasic()
	s.Require().ErrorContains(err, "identity label is too long")

	err = msg("", "label").ValidateBasic()
	s.Require().ErrorIs(err, types.ErrInvalidIdentity)

	// At the limits it is accepted.
	s.Require().NoError(s.link("alice", strings.Repeat("a", types.MaxIdentityAddressLength), strings.Repeat("l", types.MaxIdentityLabelLength)))
	s.Require().Equal(64, types.MaxIdentityLabelLength)
	s.Require().Equal(128, types.MaxIdentityAddressLength)
}

// --- Remove -----------------------------------------------------------------

func (s *IdentityLimitsTestSuite) TestRemove_OnlyRevokedRecords() {
	s.Require().NoError(s.link("alice", "epix1phone", "phone"))

	err := s.remove(s.alice, "alice", "epix", "epix1missing")
	s.Require().ErrorIs(err, types.ErrIdentityNotFound)

	err = s.remove(s.alice, "alice", "epix", "epix1phone")
	s.Require().ErrorIs(err, types.ErrIdentityNotRevoked)
	s.Require().ErrorContains(err, "identity is not revoked")
	s.Require().True(s.hasIdentity("epix1phone"))

	// An empty address is not refused as such: there is just no such record.
	err = s.remove(s.alice, "alice", "epix", "")
	s.Require().ErrorIs(err, types.ErrIdentityNotFound)

	err = s.remove(s.alice, "nobody", "epix", "epix1phone")
	s.Require().ErrorIs(err, types.ErrNameNotFound)
}

func (s *IdentityLimitsTestSuite) TestRemove_OwnerOnly() {
	s.Require().NoError(s.link("alice", "epix1phone", "phone"))
	s.unlink("epix1phone")

	err := s.remove(s.bob, "alice", "epix", "epix1phone")
	s.Require().ErrorIs(err, types.ErrNotOwner)
	s.Require().True(s.hasIdentity("epix1phone"))
}

func (s *IdentityLimitsTestSuite) TestRemove_DeletesRecordAndKeepsTombstone() {
	s.Require().NoError(s.link("alice", "epix1phone", "phone"))
	s.Require().NoError(s.link("alice", "epix1laptop", "laptop"))
	s.ctx = s.ctx.WithBlockHeight(110)
	s.unlink("epix1phone")
	rootBefore, _ := s.keeper.GetContentRoot(s.ctx, "epix", "alice")

	s.ctx = s.ctx.WithBlockHeight(120).WithEventManager(sdk.NewEventManager())
	s.Require().NoError(s.remove(s.alice, "Alice", "EPIX", "epix1phone"))

	// The Cosmos event.
	var removed bool
	for _, ev := range s.ctx.EventManager().Events() {
		if ev.Type == "xid_identity_removed" {
			removed = true
			name, _ := ev.GetAttribute("name")
			addr, _ := ev.GetAttribute("address")
			s.Require().Equal("alice.epix", name.Value)
			s.Require().Equal("epix1phone", addr.Value)
		}
	}
	s.Require().True(removed, "xid_identity_removed event")

	// Gone from the per-name list and from the proven leaf.
	s.Require().False(s.hasIdentity("epix1phone"))
	s.Require().True(s.hasIdentity("epix1laptop"))
	_, found := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", "epix1phone")
	s.Require().False(found)

	res, err := s.keeper.ResolveWithProof(s.ctx, &types.QueryResolveWithProofRequest{Name: "alice", Tld: "epix"})
	s.Require().NoError(err)
	pre, err := hex.DecodeString(res.LeafPreimage)
	s.Require().NoError(err)
	s.Require().NotContains(string(pre), "epix1phone")
	s.Require().Contains(string(pre), "epix1laptop")
	for _, id := range res.Domain.Identities {
		s.Require().NotEqual("epix1phone", id.Address)
	}
	requireProvable(s.T(), s.ctx, s.keeper, "alice")
	requireProvable(s.T(), s.ctx, s.keeper, "bob")

	// The content root covers active identities only, so it is unchanged.
	rootAfter, _ := s.keeper.GetContentRoot(s.ctx, "epix", "alice")
	s.Require().Equal(rootBefore, rootAfter)

	// Reverse lookup no longer reports the name.
	rev, err := s.keeper.ReverseResolveByIdentity(s.ctx, &types.QueryReverseResolveByIdentityRequest{Address: "epix1phone"})
	s.Require().NoError(err)
	s.Require().Nil(rev.NameRecord)
	s.Require().Nil(rev.Identity)

	// A revoked but not removed identity still resolves as today.
	s.unlink("epix1laptop")
	rev, err = s.keeper.ReverseResolveByIdentity(s.ctx, &types.QueryReverseResolveByIdentityRequest{Address: "epix1laptop"})
	s.Require().NoError(err)
	s.Require().NotNil(rev.NameRecord)
	s.Require().Equal("alice", rev.NameRecord.Name)
	s.Require().False(rev.Identity.Active)

	// The tombstone keeps the address bound to alice.epix.
	tld, name, found := s.keeper.GetLinkedIdentityOwner(s.ctx, "epix1phone")
	s.Require().True(found)
	s.Require().Equal("epix", tld)
	s.Require().Equal("alice", name)
	err = s.link("bob", "epix1phone", "stolen")
	s.Require().ErrorIs(err, types.ErrIdentityAlreadyLinked)

	// A second remove finds nothing.
	s.Require().ErrorIs(s.remove(s.alice, "alice", "epix", "epix1phone"), types.ErrIdentityNotFound)
}

func (s *IdentityLimitsTestSuite) TestRemove_SameNameRelinkStartsFresh() {
	s.Require().NoError(s.link("alice", "epix1phone", "phone"))
	s.ctx = s.ctx.WithBlockHeight(110)
	s.unlink("epix1phone")
	s.ctx = s.ctx.WithBlockHeight(120)
	s.Require().NoError(s.remove(s.alice, "alice", "epix", "epix1phone"))

	s.ctx = s.ctx.WithBlockHeight(130)
	s.Require().NoError(s.link("alice", "epix1phone", "new phone"))
	id, found := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", "epix1phone")
	s.Require().True(found)
	s.Require().True(id.Active)
	s.Require().Equal(uint64(130), id.AddedAt)
	s.Require().Zero(id.RevokedAt)
	s.Require().Zero(id.RevokedAtTime)
	s.Require().Equal("new phone", id.Label)

	rev, err := s.keeper.ReverseResolveByIdentity(s.ctx, &types.QueryReverseResolveByIdentityRequest{Address: "epix1phone"})
	s.Require().NoError(err)
	s.Require().NotNil(rev.NameRecord)
	s.Require().Equal("alice", rev.NameRecord.Name)
	requireProvable(s.T(), s.ctx, s.keeper, "alice")
}

func (s *IdentityLimitsTestSuite) TestRemove_RlnCommitmentIndexClean() {
	commitment := strings.Repeat("0", 63) + "9"
	msg := &types.MsgLinkIdentity{Owner: s.alice.String(), Name: "alice", Tld: "epix", Identity: types.LinkedIdentity{Address: "epix1rln", RlnCommitment: commitment}}
	_, err := s.keeper.LinkIdentity(s.ctx, msg)
	s.Require().NoError(err)
	s.unlink("epix1rln")
	s.Require().NoError(s.remove(s.alice, "alice", "epix", "epix1rln"))
	roster, err := s.keeper.RlnRoster(s.ctx, &types.QueryRlnRosterRequest{})
	s.Require().NoError(err)
	s.Require().Empty(roster.Entries)

	// A revoked record that still carries a commitment (not reachable through
	// the Msg handlers) has its index entry released on removal.
	store := s.ctx.KVStore(s.key)
	stale := types.LinkedIdentity{Address: "epix1stale", Active: false, RevokedAt: 1, RlnCommitment: commitment}
	bz, err := json.Marshal(stale)
	s.Require().NoError(err)
	store.Set(types.LinkedIdentityKey("epix", "alice", "epix1stale"), bz)
	store.Set(types.RlnCommitmentKey(commitment), []byte(`{"tld":"epix","name":"alice","address":"epix1stale"}`))
	roster, err = s.keeper.RlnRoster(s.ctx, &types.QueryRlnRosterRequest{})
	s.Require().NoError(err)
	s.Require().Len(roster.Entries, 1)

	s.Require().NoError(s.remove(s.alice, "alice", "epix", "epix1stale"))
	roster, err = s.keeper.RlnRoster(s.ctx, &types.QueryRlnRosterRequest{})
	s.Require().NoError(err)
	s.Require().Empty(roster.Entries)
	s.Require().False(store.Has(types.RlnCommitmentKey(commitment)))
}

func (s *IdentityLimitsTestSuite) TestRemove_KeeperDirect() {
	err := s.keeper.RemoveLinkedIdentityEntry(s.ctx, "epix", "alice", "epix1none")
	s.Require().ErrorIs(err, types.ErrIdentityNotFound)

	s.Require().NoError(s.link("alice", "epix1phone", "phone"))
	err = s.keeper.RemoveLinkedIdentityEntry(s.ctx, "epix", "alice", "epix1phone")
	s.Require().ErrorIs(err, types.ErrIdentityNotRevoked)

	s.unlink("epix1phone")
	digestBefore, _ := s.keeper.GetStateDigest(s.ctx)
	s.Require().NoError(s.keeper.RemoveLinkedIdentityEntry(s.ctx, "epix", "alice", "epix1phone"))
	digestAfter, _ := s.keeper.GetStateDigest(s.ctx)
	s.Require().NotEqual(digestBefore.Digest, digestAfter.Digest, "the leaf and digest must change")
	requireProvable(s.T(), s.ctx, s.keeper, "alice")
}
