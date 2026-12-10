package keeper_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/suite"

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

// noopBank accepts every fee transfer and burn so RegisterName can run without
// a real bank module.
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

type MsgServerTestSuite struct {
	suite.Suite

	ctx    sdk.Context
	keeper keeper.Keeper
	alice  sdk.AccAddress
	bob    sdk.AccAddress
}

func TestMsgServerTestSuite(t *testing.T) {
	suite.Run(t, new(MsgServerTestSuite))
}

func (s *MsgServerTestSuite) SetupTest() {
	encCfg := moduletestutil.MakeTestEncodingConfig()
	key := storetypes.NewKVStoreKey(types.StoreKey)
	testCtx := testutil.DefaultContextWithDB(s.T(), key, storetypes.NewTransientStoreKey("transient_test"))
	s.ctx = testCtx.Ctx.WithBlockHeight(1)
	s.keeper = keeper.NewKeeper(encCfg.Codec, key, authtypes.NewModuleAddress("gov").String(), noopBank{}, nil, nil)
	s.alice = sdk.AccAddress([]byte("alice_______________"))
	s.bob = sdk.AccAddress([]byte("bob_________________"))

	s.keeper.SetTLDConfig(s.ctx, types.TLDConfig{
		Tld:        "epix",
		Enabled:    true,
		PriceTiers: []types.PriceTier{{MaxLength: 64, Price: math.NewInt(1)}},
	})

	// The first registration initializes the Merkle tree with a full rebuild,
	// so register a lowercase name first: every later write goes through the
	// incremental UpdateDomainInTree path that the case bug affected.
	_, err := s.keeper.RegisterName(s.ctx, xidtestutil.CommitForTest(s.ctx, s.keeper, &types.MsgRegisterName{Owner: s.alice.String(), Name: "first", Tld: "epix"}))
	s.Require().NoError(err)
}

// requireProvable asserts that name.tld has a Merkle leaf whose hash matches the
// current record data, and that the proof root is the stored state digest.
func (s *MsgServerTestSuite) requireProvable(name, tld string) *types.QueryResolveWithProofResponse {
	res, err := s.keeper.ResolveWithProof(s.ctx, &types.QueryResolveWithProofRequest{Name: name, Tld: tld})
	s.Require().NoError(err)
	pre, err := hex.DecodeString(res.LeafPreimage)
	s.Require().NoError(err)
	sum := sha256.Sum256(pre)
	s.Require().Equal(hex.EncodeToString(sum[:]), res.Proof.LeafHash, "leaf hash must match the current record data")
	s.Require().Equal(res.Root, res.Proof.Root)
	return res
}

func (s *MsgServerTestSuite) TestRegisterName_MixedCaseUpdatesCanonicalLeaf() {
	_, err := s.keeper.RegisterName(s.ctx, xidtestutil.CommitForTest(s.ctx, s.keeper, &types.MsgRegisterName{Owner: s.alice.String(), Name: "Alice", Tld: "EPIX"}))
	s.Require().NoError(err)

	_, found := s.keeper.GetLeafIndex(s.ctx, "epix", "alice")
	s.Require().True(found, "the stored lowercase name must get a Merkle leaf")
	_, found = s.keeper.GetLeafIndex(s.ctx, "EPIX", "Alice")
	s.Require().False(found, "no leaf may be created for the non-canonical spelling")

	s.requireProvable("alice", "epix")
	// Mixed-case queries resolve to the same record.
	s.requireProvable("ALICE", "Epix")
}

func (s *MsgServerTestSuite) TestTransferName_MixedCaseUpdatesCanonicalLeaf() {
	_, err := s.keeper.RegisterName(s.ctx, xidtestutil.CommitForTest(s.ctx, s.keeper, &types.MsgRegisterName{Owner: s.alice.String(), Name: "alice", Tld: "epix"}))
	s.Require().NoError(err)

	_, err = s.keeper.TransferName(s.ctx, &types.MsgTransferName{Owner: s.alice.String(), NewOwner: s.bob.String(), Name: "Alice", Tld: "EPIX"})
	s.Require().NoError(err)

	res := s.requireProvable("alice", "epix")
	s.Require().Equal(s.bob.String(), res.Domain.Record.Owner)
}

func (s *MsgServerTestSuite) TestOwnerWrites_AcceptMixedCaseName() {
	_, err := s.keeper.RegisterName(s.ctx, xidtestutil.CommitForTest(s.ctx, s.keeper, &types.MsgRegisterName{Owner: s.alice.String(), Name: "alice", Tld: "epix"}))
	s.Require().NoError(err)

	_, err = s.keeper.UpdateProfile(s.ctx, &types.MsgUpdateProfile{Owner: s.alice.String(), Name: "Alice", Tld: "EPIX", Profile: types.Profile{Bio: "hi"}})
	s.Require().NoError(err)
	profile, found := s.keeper.GetProfileRecord(s.ctx, "epix", "alice")
	s.Require().True(found)
	s.Require().Equal("hi", profile.Bio)

	record := types.DNSRecord{RecordType: types.DNSRecordTypeA, Value: "1.2.3.4", Ttl: 300}
	_, err = s.keeper.SetDNSRecord(s.ctx, &types.MsgSetDNSRecord{Owner: s.alice.String(), Name: "ALICE", Tld: "epix", Record: record})
	s.Require().NoError(err)
	_, found = s.keeper.GetDNSRecordEntry(s.ctx, "epix", "alice", types.DNSRecordTypeA)
	s.Require().True(found)

	_, err = s.keeper.DeleteDNSRecord(s.ctx, &types.MsgDeleteDNSRecord{Owner: s.alice.String(), Name: "Alice", Tld: "epix", RecordType: types.DNSRecordTypeA})
	s.Require().NoError(err)

	identity := types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("identity"), Label: "l"}
	_, err = s.keeper.LinkIdentity(s.ctx, xidtestutil.SignLinkForTest(s.ctx.ChainID(), &types.MsgLinkIdentity{Owner: s.alice.String(), Name: "Alice", Tld: "epix", Identity: identity}))
	s.Require().NoError(err)

	rln := &types.MsgSetRlnCommitment{Owner: s.alice.String(), Name: "Alice", Tld: "EPIX", Address: xidtestutil.TestIdentityAddress("identity"), Commitment: commitment("7")}
	s.Require().NoError(rln.ValidateBasic())
	_, err = s.keeper.SetRlnCommitment(s.ctx, rln)
	s.Require().NoError(err)
	linked, found := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", xidtestutil.TestIdentityAddress("identity"))
	s.Require().True(found)
	s.Require().Equal(commitment("7"), linked.RlnCommitment)
	_, found = s.keeper.GetLeafIndex(s.ctx, "EPIX", "Alice")
	s.Require().False(found, "no leaf may be created for the non-canonical spelling")
	s.requireProvable("alice", "epix")

	_, err = s.keeper.UnlinkIdentity(s.ctx, &types.MsgUnlinkIdentity{Owner: s.alice.String(), Name: "Alice", Tld: "epix", Address: xidtestutil.TestIdentityAddress("identity")})
	s.Require().NoError(err)

	_, err = s.keeper.SetPrimaryName(s.ctx, &types.MsgSetPrimaryName{Owner: s.alice.String(), Name: "Alice", Tld: "EPIX"})
	s.Require().NoError(err)
	tld, name, found := s.keeper.GetPrimaryNameEntry(s.ctx, s.alice)
	s.Require().True(found)
	s.Require().Equal("epix", tld)
	s.Require().Equal("alice", name)

	s.requireProvable("alice", "epix")
}

func (s *MsgServerTestSuite) TestCreateTLD_StoresLowercase() {
	_, err := s.keeper.CreateTLD(s.ctx, &types.MsgCreateTLD{
		Authority: s.keeper.GetAuthority(),
		TldConfig: types.TLDConfig{Tld: "XYZ", Enabled: true, PriceTiers: []types.PriceTier{{MaxLength: 64, Price: math.NewInt(1)}}},
	})
	s.Require().NoError(err)
	s.Require().True(s.keeper.HasTLDConfig(s.ctx, "xyz"))
	s.Require().False(s.keeper.HasTLDConfig(s.ctx, "XYZ"))

	// The new TLD is usable for registration, which always lowercases the TLD.
	_, err = s.keeper.RegisterName(s.ctx, xidtestutil.CommitForTest(s.ctx, s.keeper, &types.MsgRegisterName{Owner: s.alice.String(), Name: "alice", Tld: "XYZ"}))
	s.Require().NoError(err)
}

// The DNS record key holds 16 bits of the record type. A delete with a
// larger type used to be cut to those bits and remove the record of another
// type (65537 removed the A record, type 1).
func (s *MsgServerTestSuite) TestDeleteDNSRecord_RefusesTypeAbove16Bits() {
	record := types.DNSRecord{RecordType: types.DNSRecordTypeA, Value: "1.2.3.4", Ttl: 300}
	_, err := s.keeper.SetDNSRecord(s.ctx, &types.MsgSetDNSRecord{Owner: s.alice.String(), Name: "first", Tld: "epix", Record: record})
	s.Require().NoError(err)

	for _, recordType := range []uint32{65536 + types.DNSRecordTypeA, 65536} {
		msg := &types.MsgDeleteDNSRecord{Owner: s.alice.String(), Name: "first", Tld: "epix", RecordType: recordType}
		s.Require().ErrorIs(msg.ValidateBasic(), types.ErrInvalidDNSRecord, "type %d", recordType)
		// The handler refuses it too, for callers that skip ValidateBasic.
		_, err = s.keeper.DeleteDNSRecord(s.ctx, msg)
		s.Require().ErrorIs(err, types.ErrInvalidDNSRecord, "type %d", recordType)
	}
	_, found := s.keeper.GetDNSRecordEntry(s.ctx, "epix", "first", types.DNSRecordTypeA)
	s.Require().True(found, "the A record must still be there")

	// A type outside the supported set can still be deleted, so a record an
	// earlier binary accepted through the precompile is not stuck.
	s.keeper.SetDNSRecordEntry(s.ctx, "epix", "first", types.DNSRecord{RecordType: 99, Value: "old"})
	msg := &types.MsgDeleteDNSRecord{Owner: s.alice.String(), Name: "first", Tld: "epix", RecordType: 99}
	s.Require().NoError(msg.ValidateBasic())
	_, err = s.keeper.DeleteDNSRecord(s.ctx, msg)
	s.Require().NoError(err)

	msg.RecordType = types.DNSRecordTypeA
	s.Require().NoError(msg.ValidateBasic())
	_, err = s.keeper.DeleteDNSRecord(s.ctx, msg)
	s.Require().NoError(err)
	s.Require().Empty(s.keeper.GetAllDNSRecords(s.ctx, "epix", "first"))
}

// The precompile of v0.7.5 stored a DNS record of type 0 and an identity
// with an empty address without a check. The owner must still be able to
// delete, unlink and remove such records with the Cosmos messages.
func (s *MsgServerTestSuite) TestRecordsOfTheOldPrecompile_CanBeRemoved() {
	// Write the records the way v0.7.5 stored them. The import path does not
	// validate the identity fields.
	s.keeper.SetDNSRecordEntry(s.ctx, "epix", "first", types.DNSRecord{RecordType: 0, Value: "x"})
	s.Require().NoError(s.keeper.ImportLinkedIdentityEntry(s.ctx, "epix", "first", types.LinkedIdentity{Address: "", Active: true}))
	s.keeper.UpdateDomainInTree(s.ctx, "epix", "first")
	s.Require().Len(s.keeper.GetAllDNSRecords(s.ctx, "epix", "first"), 1)
	s.Require().Equal(1, s.keeper.CountLinkedIdentities(s.ctx, "epix", "first"))

	deleteMsg := &types.MsgDeleteDNSRecord{Owner: s.alice.String(), Name: "first", Tld: "epix", RecordType: 0}
	s.Require().NoError(deleteMsg.ValidateBasic())
	_, err := s.keeper.DeleteDNSRecord(s.ctx, deleteMsg)
	s.Require().NoError(err)
	s.Require().Empty(s.keeper.GetAllDNSRecords(s.ctx, "epix", "first"))
	// With the record gone the same message reports that there is none.
	_, err = s.keeper.DeleteDNSRecord(s.ctx, deleteMsg)
	s.Require().ErrorIs(err, types.ErrDNSRecordNotFound)

	unlinkMsg := &types.MsgUnlinkIdentity{Owner: s.alice.String(), Name: "first", Tld: "epix", Address: ""}
	s.Require().NoError(unlinkMsg.ValidateBasic())
	_, err = s.keeper.UnlinkIdentity(s.ctx, unlinkMsg)
	s.Require().NoError(err)
	identity, found := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "first", "")
	s.Require().True(found)
	s.Require().False(identity.Active)

	removeMsg := &types.MsgRemoveIdentity{Owner: s.alice.String(), Name: "first", Tld: "epix", Address: ""}
	s.Require().NoError(removeMsg.ValidateBasic())
	_, err = s.keeper.RemoveIdentity(s.ctx, removeMsg)
	s.Require().NoError(err)
	s.Require().Zero(s.keeper.CountLinkedIdentities(s.ctx, "epix", "first"))
	_, err = s.keeper.RemoveIdentity(s.ctx, removeMsg)
	s.Require().ErrorIs(err, types.ErrIdentityNotFound)
	s.requireProvable("first", "epix")

	// Linking an empty address and setting a record of type 0 are still refused.
	linkMsg := &types.MsgLinkIdentity{Owner: s.alice.String(), Name: "first", Tld: "epix", Identity: types.LinkedIdentity{Address: "", Label: "label"}}
	s.Require().ErrorIs(linkMsg.ValidateBasic(), types.ErrInvalidIdentity)
	setMsg := &types.MsgSetDNSRecord{Owner: s.alice.String(), Name: "first", Tld: "epix", Record: types.DNSRecord{RecordType: 0, Value: "x", Ttl: 300}}
	s.Require().ErrorIs(setMsg.ValidateBasic(), types.ErrInvalidDNSRecord)

	// The state without the records exports as a valid genesis.
	s.Require().NoError(xid.ExportGenesis(s.ctx, s.keeper).Validate())
}

// A param update with name lengths above the 64 character limit of a name is
// refused. A min_name_length above it used to be stored, and from then on
// every registration failed.
func (s *MsgServerTestSuite) TestUpdateParams_RefusesNameLengthsAboveTheNameLimit() {
	authority := authtypes.NewModuleAddress("gov").String()
	before := s.keeper.GetParams(s.ctx)

	for _, params := range []types.Params{
		{FeeDenom: before.FeeDenom, MinNameLength: 100, MaxNameLength: 100},
		{FeeDenom: before.FeeDenom, MinNameLength: 1, MaxNameLength: types.MaxNameLabelLength + 1},
	} {
		_, err := s.keeper.UpdateParams(s.ctx, &types.MsgUpdateParams{Authority: authority, Params: params})
		s.Require().ErrorContains(err, "max name length")
		s.Require().Equal(before, s.keeper.GetParams(s.ctx))
	}
	_, err := s.keeper.RegisterName(s.ctx, xidtestutil.CommitForTest(s.ctx, s.keeper, &types.MsgRegisterName{Owner: s.alice.String(), Name: "second", Tld: "epix"}))
	s.Require().NoError(err)

	// The limit itself is accepted.
	_, err = s.keeper.UpdateParams(s.ctx, &types.MsgUpdateParams{
		Authority: authority,
		Params:    types.Params{FeeDenom: before.FeeDenom, MinNameLength: 2, MaxNameLength: types.MaxNameLabelLength},
	})
	s.Require().NoError(err)
}
