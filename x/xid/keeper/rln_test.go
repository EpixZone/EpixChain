package keeper_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/cosmos/evm/x/xid/keeper"
	"github.com/cosmos/evm/x/xid/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

// RlnRosterTestSuite covers the on-chain RLN roster: each active linked
// identity may carry one RLN membership commitment, a commitment belongs to
// one identity at a time, revoking the identity releases it, and the roster
// lists the active commitments in order.
type RlnRosterTestSuite struct {
	suite.Suite

	ctx    sdk.Context
	keeper keeper.Keeper
	owner  string
}

func TestRlnRosterTestSuite(t *testing.T) {
	suite.Run(t, new(RlnRosterTestSuite))
}

func (s *RlnRosterTestSuite) SetupTest() {
	encCfg := moduletestutil.MakeTestEncodingConfig()
	key := storetypes.NewKVStoreKey(types.StoreKey)
	testCtx := testutil.DefaultContextWithDB(s.T(), key, storetypes.NewTransientStoreKey("transient_test"))
	s.ctx = testCtx.Ctx
	s.keeper = keeper.NewKeeper(encCfg.Codec, key, authtypes.NewModuleAddress("gov").String(), nil, nil, nil)
	s.owner = sdk.AccAddress(make([]byte, 20)).String()
	for _, name := range []string{"alice", "bob"} {
		s.keeper.SetNameRecord(s.ctx, types.NameRecord{Name: name, Tld: "epix", Owner: s.owner})
	}
}

// commitment returns a valid commitment (a small BN254 field element).
func commitment(digit string) string {
	return strings.Repeat("0", 63) + digit
}

func (s *RlnRosterTestSuite) roster() []types.RlnRosterEntry {
	res, err := s.keeper.RlnRoster(s.ctx, &types.QueryRlnRosterRequest{})
	s.Require().NoError(err)
	return res.Entries
}

func (s *RlnRosterTestSuite) TestCommitmentFormat() {
	// The BN254 scalar modulus, as 32 little-endian bytes in hex.
	modulus := "010000f093f5e1439170b97948e833285d588181b64550b829a031e1724e6430"
	modulusMinusOne := "000000f093f5e1439170b97948e833285d588181b64550b829a031e1724e6430"
	for _, bad := range []string{
		"abc",                   // too short
		strings.Repeat("0", 64), // zero
		strings.ToUpper(commitment("a")),
		strings.Repeat("g", 64), // not hex
		modulus,                 // equal to the field modulus
		strings.Repeat("f", 64), // above it
	} {
		s.Require().Error(types.ValidateRlnCommitment(bad), bad)
	}
	s.Require().NoError(types.ValidateRlnCommitment(""))
	s.Require().NoError(types.ValidateRlnCommitment(commitment("1")))
	s.Require().NoError(types.ValidateRlnCommitment(modulusMinusOne))
	// A little-endian element whose first (lowest) byte is above the
	// modulus' top byte: read big-endian it would be refused.
	s.Require().NoError(types.ValidateRlnCommitment("f2c1e5a8c1d1b0c8c7a3f3f8a9b2c4d6e8f0a1b2c3d4e5f60718293a4b5c6d0e"))
}

func (s *RlnRosterTestSuite) TestLinkCarriesACommitmentIntoTheRoster() {
	s.Require().NoError(s.keeper.SetLinkedIdentityEntry(s.ctx, "epix", "alice",
		types.LinkedIdentity{Address: "epix1alicenode", RlnCommitment: commitment("2")}))
	s.Require().NoError(s.keeper.SetLinkedIdentityEntry(s.ctx, "epix", "bob",
		types.LinkedIdentity{Address: "epix1bobnode", RlnCommitment: commitment("1")}))
	roster := s.roster()
	s.Require().Len(roster, 2)
	s.Require().Equal(commitment("1"), roster[0].Commitment, "ordered by commitment")
	s.Require().Equal("bob", roster[0].Name)
	s.Require().Equal("epix1alicenode", roster[1].Address)
}

func (s *RlnRosterTestSuite) TestACommitmentBelongsToOneIdentity() {
	c := commitment("3")
	s.Require().NoError(s.keeper.SetLinkedIdentityEntry(s.ctx, "epix", "alice",
		types.LinkedIdentity{Address: "epix1alicenode", RlnCommitment: c}))
	err := s.keeper.SetLinkedIdentityEntry(s.ctx, "epix", "bob",
		types.LinkedIdentity{Address: "epix1bobnode", RlnCommitment: c})
	s.Require().ErrorIs(err, types.ErrRlnCommitmentTaken)
	// Re-linking the same identity with its own commitment is fine.
	s.Require().NoError(s.keeper.SetLinkedIdentityEntry(s.ctx, "epix", "alice",
		types.LinkedIdentity{Address: "epix1alicenode", RlnCommitment: c}))
	s.Require().Len(s.roster(), 1)
}

func (s *RlnRosterTestSuite) TestSetReplaceClearAndRevoke() {
	s.Require().NoError(s.keeper.SetLinkedIdentityEntry(s.ctx, "epix", "alice",
		types.LinkedIdentity{Address: "epix1alicenode"}))
	s.Require().Empty(s.roster())

	// Set, then replace: the old commitment is released.
	s.Require().NoError(s.keeper.SetRlnCommitmentEntry(s.ctx, "epix", "alice", "epix1alicenode", commitment("4")))
	s.Require().NoError(s.keeper.SetRlnCommitmentEntry(s.ctx, "epix", "alice", "epix1alicenode", commitment("5")))
	roster := s.roster()
	s.Require().Len(roster, 1)
	s.Require().Equal(commitment("5"), roster[0].Commitment)
	identity, _ := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", "epix1alicenode")
	s.Require().Equal(commitment("5"), identity.RlnCommitment)

	// Clear.
	s.Require().NoError(s.keeper.SetRlnCommitmentEntry(s.ctx, "epix", "alice", "epix1alicenode", ""))
	s.Require().Empty(s.roster())

	// Revoking the identity removes it from the roster and frees the
	// commitment for another identity.
	s.Require().NoError(s.keeper.SetRlnCommitmentEntry(s.ctx, "epix", "alice", "epix1alicenode", commitment("6")))
	s.Require().NoError(s.keeper.RevokeLinkedIdentityEntry(s.ctx, "epix", "alice", "epix1alicenode"))
	s.Require().Empty(s.roster())
	s.Require().NoError(s.keeper.SetLinkedIdentityEntry(s.ctx, "epix", "bob",
		types.LinkedIdentity{Address: "epix1bobnode", RlnCommitment: commitment("6")}))

	// A revoked or unknown identity cannot take a commitment.
	err := s.keeper.SetRlnCommitmentEntry(s.ctx, "epix", "alice", "epix1alicenode", commitment("7"))
	s.Require().ErrorIs(err, types.ErrIdentityNotFound)
}

func (s *RlnRosterTestSuite) TestOnlyTheOwnerSetsACommitment() {
	s.Require().NoError(s.keeper.SetLinkedIdentityEntry(s.ctx, "epix", "alice",
		types.LinkedIdentity{Address: "epix1alicenode"}))
	stranger := sdk.AccAddress([]byte("stranger-address-0000")).String()
	_, err := s.keeper.SetRlnCommitment(s.ctx, &types.MsgSetRlnCommitment{
		Owner: stranger, Name: "alice", Tld: "epix", Address: "epix1alicenode", Commitment: commitment("8"),
	})
	s.Require().ErrorIs(err, types.ErrNotOwner)
	s.Require().Empty(s.roster())
}

// The commitment is part of the domain leaf, so it is covered by the
// attested state digest: setting one changes the digest.
func (s *RlnRosterTestSuite) TestCommitmentIsPartOfTheAttestedDigest() {
	s.Require().NoError(s.keeper.SetLinkedIdentityEntry(s.ctx, "epix", "alice",
		types.LinkedIdentity{Address: "epix1alicenode"}))
	before := s.keeper.RecomputeAndStoreStateDigest(s.ctx)
	_, err := s.keeper.SetRlnCommitment(s.ctx, &types.MsgSetRlnCommitment{
		Owner: s.owner, Name: "alice", Tld: "epix", Address: "epix1alicenode", Commitment: commitment("9"),
	})
	s.Require().NoError(err)
	after := s.keeper.RecomputeAndStoreStateDigest(s.ctx)
	s.Require().NotEqual(before, after)
}
