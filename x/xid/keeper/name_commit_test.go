package keeper_test

import (
	"bytes"

	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

var testSecret = bytes.Repeat([]byte{7}, 32)

func (s *MsgServerTestSuite) commit(owner sdk.AccAddress, height int64, name string, secret []byte) []byte {
	c := types.ComputeNameCommitment(name, "epix", owner.Bytes(), secret)
	_, err := s.keeper.CommitName(s.ctx.WithBlockHeight(height), &types.MsgCommitName{Owner: owner.String(), Commitment: c})
	s.Require().NoError(err)
	return c
}

func (s *MsgServerTestSuite) register(owner sdk.AccAddress, height int64, name string, secret []byte) error {
	_, err := s.keeper.RegisterName(s.ctx.WithBlockHeight(height), &types.MsgRegisterName{
		Owner: owner.String(), Name: name, Tld: "epix", Secret: secret,
	})
	return err
}

func (s *MsgServerTestSuite) TestRegister_NeedsACommitment() {
	err := s.register(s.alice, 10, "alice", testSecret)
	s.Require().ErrorIs(err, types.ErrNameCommitNotFound)
	s.Require().False(s.keeper.HasNameRecord(s.ctx, "epix", "alice"))

	msg := &types.MsgRegisterName{Owner: s.alice.String(), Name: "alice", Tld: "epix"}
	s.Require().ErrorIs(msg.ValidateBasic(), types.ErrInvalidNameCommit, "a registration without a secret is refused")
}

func (s *MsgServerTestSuite) TestRegister_CommitmentAgeWindow() {
	c := s.commit(s.alice, 10, "alice", testSecret)

	// Not in the block of the commitment.
	s.Require().ErrorIs(s.register(s.alice, 10, "alice", testSecret), types.ErrNameCommitTooNew)
	// Not after the window.
	s.Require().ErrorIs(s.register(s.alice, 10+int64(types.NameCommitMaxAgeBlocks)+1, "alice", testSecret), types.ErrNameCommitExpired)
	// A wrong secret matches no commitment.
	s.Require().ErrorIs(s.register(s.alice, 11, "alice", bytes.Repeat([]byte{8}, 32)), types.ErrNameCommitNotFound)
	// Another name with the same secret matches no commitment.
	s.Require().ErrorIs(s.register(s.alice, 11, "alicia", testSecret), types.ErrNameCommitNotFound)

	// The last block of the window works, and the commitment is used up.
	s.Require().NoError(s.register(s.alice, 10+int64(types.NameCommitMaxAgeBlocks), "alice", testSecret))
	s.Require().True(s.keeper.HasNameRecord(s.ctx, "epix", "alice"))
	_, found := s.keeper.GetNameCommit(s.ctx, s.alice, c)
	s.Require().False(found)
	s.Require().Empty(s.heightIndex())
}

// A commitment seen in a block is of no use to anyone else: copied under
// another account it hashes to another value at the reveal.
func (s *MsgServerTestSuite) TestRegister_CopiedCommitmentIsUseless() {
	c := types.ComputeNameCommitment("alice", "epix", s.alice.Bytes(), testSecret)
	_, err := s.keeper.CommitName(s.ctx.WithBlockHeight(10), &types.MsgCommitName{Owner: s.bob.String(), Commitment: c})
	s.Require().NoError(err)

	// Even with the secret (seen in alice's pending registration), bob cannot
	// register the name with the commitment he copied.
	s.Require().ErrorIs(s.register(s.bob, 11, "alice", testSecret), types.ErrNameCommitNotFound)
	s.Require().ErrorIs(s.register(s.alice, 11, "alice", testSecret), types.ErrNameCommitNotFound,
		"alice's registration needs her own commitment")

	s.commit(s.alice, 10, "alice", testSecret)
	s.Require().NoError(s.register(s.alice, 11, "alice", testSecret))
}

func (s *MsgServerTestSuite) TestCommitName_CannotBeRestartedWhileUsable() {
	c := s.commit(s.alice, 10, "alice", testSecret)
	_, err := s.keeper.CommitName(s.ctx.WithBlockHeight(12), &types.MsgCommitName{Owner: s.alice.String(), Commitment: c})
	s.Require().ErrorIs(err, types.ErrNameCommitExists)

	// An expired one that is not pruned yet is replaced, with its index entry.
	later := 10 + int64(types.NameCommitMaxAgeBlocks) + 1
	s.commit(s.alice, later, "alice", testSecret)
	committedAt, found := s.keeper.GetNameCommit(s.ctx, s.alice, c)
	s.Require().True(found)
	s.Require().Equal(uint64(later), committedAt)
	s.Require().Len(s.heightIndex(), 1)
	s.Require().NoError(s.register(s.alice, later+1, "alice", testSecret))
}

func (s *MsgServerTestSuite) TestCommitName_Validation() {
	for _, msg := range []*types.MsgCommitName{
		{Owner: s.alice.String(), Commitment: nil},
		{Owner: s.alice.String(), Commitment: make([]byte, 31)},
		{Owner: s.alice.String(), Commitment: make([]byte, 33)},
	} {
		s.Require().ErrorIs(msg.ValidateBasic(), types.ErrInvalidNameCommit)
		_, err := s.keeper.CommitName(s.ctx, msg)
		s.Require().ErrorIs(err, types.ErrInvalidNameCommit, "the keeper checks it too")
	}
	long := sdk.AccAddress(bytes.Repeat([]byte{1}, 32))
	_, err := s.keeper.CommitName(s.ctx, &types.MsgCommitName{Owner: long.String(), Commitment: make([]byte, 32)})
	s.Require().Error(err)
}

func (s *MsgServerTestSuite) TestBeginBlock_PrunesExpiredCommitments() {
	old := s.commit(s.alice, 10, "alice", testSecret)
	live := s.commit(s.bob, 20, "bob", testSecret)

	// At height 10 + max + 1 the first one is expired, the second is not.
	s.Require().NoError(s.keeper.BeginBlock(s.ctx.WithBlockHeight(10 + int64(types.NameCommitMaxAgeBlocks) + 1)))
	_, found := s.keeper.GetNameCommit(s.ctx, s.alice, old)
	s.Require().False(found)
	_, found = s.keeper.GetNameCommit(s.ctx, s.bob, live)
	s.Require().True(found)
	s.Require().Len(s.heightIndex(), 1)

	s.Require().NoError(s.keeper.BeginBlock(s.ctx.WithBlockHeight(20 + int64(types.NameCommitMaxAgeBlocks) + 1)))
	s.Require().Empty(s.heightIndex())
}

// At most NameCommitPruneLimit expired commitments go per block.
func (s *MsgServerTestSuite) TestBeginBlock_PruneIsBounded() {
	n := types.NameCommitPruneLimit + 5
	for i := 0; i < n; i++ {
		secret := bytes.Repeat([]byte{byte(i), byte(i >> 8)}, 16)
		s.commit(s.alice, 10, "alice", secret)
	}
	at := s.ctx.WithBlockHeight(10 + int64(types.NameCommitMaxAgeBlocks) + 1)
	s.Require().NoError(s.keeper.BeginBlock(at))
	s.Require().Len(s.heightIndex(), 5)
	s.Require().NoError(s.keeper.BeginBlock(at.WithBlockHeight(at.BlockHeight() + 1)))
	s.Require().Empty(s.heightIndex())
}

func (s *MsgServerTestSuite) heightIndex() [][]byte {
	store := s.ctx.KVStore(s.keeper.StoreKeyForTest())
	it := store.Iterator(types.NameCommitByHeightPrefix(), []byte{types.NameCommitByHeightPrefix()[0] + 1})
	defer it.Close()
	var keys [][]byte
	for ; it.Valid(); it.Next() {
		keys = append(keys, it.Key())
	}
	return keys
}

// --- Identity link proof ----------------------------------------------------

// linkMsg links id to first.epix, the name the suite registers.
func (s *MsgServerTestSuite) linkMsg(owner sdk.AccAddress, id xidtestutil.TestIdentity, sig []byte) *types.MsgLinkIdentity {
	return &types.MsgLinkIdentity{
		Owner: owner.String(), Name: "first", Tld: "epix",
		Identity:          types.LinkedIdentity{Address: id.Address, Label: "phone"},
		IdentitySignature: sig,
	}
}

func (s *MsgServerTestSuite) TestLinkIdentity_NeedsTheIdentitysProof() {
	id := xidtestutil.NewTestIdentity("proof-phone")
	other := xidtestutil.NewTestIdentity("proof-other")
	chain := s.ctx.ChainID()

	for _, tc := range []struct {
		name string
		sig  []byte
	}{
		{"no signature (only an active re-link may leave it out)", nil},
		{"zero signature", make([]byte, 65)},
		{"signed by another key", other.LinkProof(chain, "first", "epix", s.alice.String())},
		{"signed for another owner", id.LinkProof(chain, "first", "epix", s.bob.String())},
		{"signed for another name", id.LinkProof(chain, "other", "epix", s.alice.String())},
		{"signed for another chain", id.LinkProof(chain+"x", "first", "epix", s.alice.String())},
	} {
		_, err := s.keeper.LinkIdentity(s.ctx, s.linkMsg(s.alice, id, tc.sig))
		s.Require().ErrorIs(err, types.ErrInvalidIdentityProof, tc.name)
	}
	s.Require().Empty(s.keeper.GetAllLinkedIdentities(s.ctx, "epix", "first"))

	_, err := s.keeper.LinkIdentity(s.ctx, s.linkMsg(s.alice, id, id.LinkProof(chain, "first", "epix", s.alice.String())))
	s.Require().NoError(err)
	linked, found := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "first", id.Address)
	s.Require().True(found)
	s.Require().True(linked.Active)
}

// After a transfer the new owner cannot reuse the proof the identity gave
// the previous owner: it names the owner.
func (s *MsgServerTestSuite) TestLinkIdentity_ProofDoesNotFollowATransfer() {
	id := xidtestutil.NewTestIdentity("proof-transfer")
	proof := id.LinkProof(s.ctx.ChainID(), "first", "epix", s.alice.String())
	_, err := s.keeper.LinkIdentity(s.ctx, s.linkMsg(s.alice, id, proof))
	s.Require().NoError(err)

	_, err = s.keeper.TransferName(s.ctx, &types.MsgTransferName{Owner: s.alice.String(), NewOwner: s.bob.String(), Name: "first", Tld: "epix"})
	s.Require().NoError(err)
	linked, _ := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "first", id.Address)
	s.Require().False(linked.Active, "the transfer revoked it")

	_, err = s.keeper.LinkIdentity(s.ctx, s.linkMsg(s.bob, id, proof))
	s.Require().ErrorIs(err, types.ErrInvalidIdentityProof)
	_, err = s.keeper.LinkIdentity(s.ctx, s.linkMsg(s.bob, id, id.LinkProof(s.ctx.ChainID(), "first", "epix", s.bob.String())))
	s.Require().NoError(err, "with a proof for the new owner it links again")
}

// Re-linking an identity that is active on the name (a new label or RLN
// commitment, for instance from another computer that does not hold its key)
// needs no proof. A revoked one does, also when the owner revoked it.
func (s *MsgServerTestSuite) TestLinkIdentity_ActiveRelinkNeedsNoProof() {
	id := xidtestutil.NewTestIdentity("proof-relink")
	_, err := s.keeper.LinkIdentity(s.ctx, s.linkMsg(s.alice, id, id.LinkProof(s.ctx.ChainID(), "first", "epix", s.alice.String())))
	s.Require().NoError(err)

	relabel := s.linkMsg(s.alice, id, nil)
	relabel.Identity.Label = "laptop"
	relabel.Identity.RlnCommitment = commitment("4")
	s.Require().NoError(relabel.ValidateBasic())
	_, err = s.keeper.LinkIdentity(s.ctx, relabel)
	s.Require().NoError(err)
	linked, _ := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "first", id.Address)
	s.Require().Equal("laptop", linked.Label)
	s.Require().Equal(commitment("4"), linked.RlnCommitment)

	// A signature that is given is checked, even when none is needed.
	bad := s.linkMsg(s.alice, id, make([]byte, 65))
	_, err = s.keeper.LinkIdentity(s.ctx, bad)
	s.Require().ErrorIs(err, types.ErrInvalidIdentityProof)

	_, err = s.keeper.UnlinkIdentity(s.ctx, &types.MsgUnlinkIdentity{Owner: s.alice.String(), Name: "first", Tld: "epix", Address: id.Address})
	s.Require().NoError(err)
	_, err = s.keeper.LinkIdentity(s.ctx, s.linkMsg(s.alice, id, nil))
	s.Require().ErrorIs(err, types.ErrInvalidIdentityProof, "re-activating a revoked identity needs its proof")

	// Only the active record of this name counts: another name's owner
	// cannot link it without a proof.
	other := xidtestutil.NewTestIdentity("proof-relink-other")
	_, err = s.keeper.LinkIdentity(s.ctx, s.linkMsg(s.alice, other, nil))
	s.Require().ErrorIs(err, types.ErrInvalidIdentityProof)

	s.Require().ErrorIs((&types.MsgLinkIdentity{
		Owner: s.alice.String(), Name: "first", Tld: "epix",
		Identity: types.LinkedIdentity{Address: id.Address}, IdentitySignature: make([]byte, 64),
	}).ValidateBasic(), types.ErrInvalidIdentityProof, "a signature of the wrong length is refused before it is sent")
}
