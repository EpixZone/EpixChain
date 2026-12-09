package xid_test

import (
	"github.com/cosmos/evm/precompiles/xid"
	"github.com/cosmos/evm/x/xid/types"
)

// updateProfile carries the avatar and the bio only, so it must leave the
// metadata a MsgUpdateProfile stored where it is.
func (s *TxTestSuite) TestUpdateProfile_KeepsMetadata() {
	metadata := []types.KeyValue{
		{Key: "twitter", Value: "@alice"},
		{Key: "site", Value: "alice.example"},
	}
	_, err := s.keeper.UpdateProfile(s.ctx, &types.MsgUpdateProfile{
		Owner:   s.owner.String(),
		Name:    "alice",
		Tld:     "epix",
		Profile: types.Profile{Avatar: "ipfs://avatar-1", Bio: "first bio", Metadata: metadata},
	})
	s.Require().NoError(err)

	s.Require().NoError(s.call(xid.UpdateProfileMethod, "alice", "epix", "ipfs://avatar-2", "second bio"))

	profile, found := s.keeper.GetProfileRecord(s.ctx, "epix", "alice")
	s.Require().True(found)
	s.Require().Equal("ipfs://avatar-2", profile.Avatar)
	s.Require().Equal("second bio", profile.Bio)
	s.Require().Equal(metadata, profile.Metadata)
}

// A call that passes the avatar and bio already stored changes nothing, so
// the name's leaf and the state digest stay the same.
func (s *TxTestSuite) TestUpdateProfile_SameValuesKeepLeaf() {
	_, err := s.keeper.UpdateProfile(s.ctx, &types.MsgUpdateProfile{
		Owner: s.owner.String(),
		Name:  "alice",
		Tld:   "epix",
		Profile: types.Profile{
			Avatar:   "ipfs://avatar-1",
			Bio:      "first bio",
			Metadata: []types.KeyValue{{Key: "twitter", Value: "@alice"}},
		},
	})
	s.Require().NoError(err)

	proofBefore, err := s.keeper.GenerateProof(s.ctx, "epix", "alice")
	s.Require().NoError(err)
	digestBefore, found := s.keeper.GetStateDigest(s.ctx)
	s.Require().True(found)

	s.Require().NoError(s.call(xid.UpdateProfileMethod, "alice", "epix", "ipfs://avatar-1", "first bio"))

	proofAfter, err := s.keeper.GenerateProof(s.ctx, "epix", "alice")
	s.Require().NoError(err)
	digestAfter, found := s.keeper.GetStateDigest(s.ctx)
	s.Require().True(found)
	s.Require().Equal(proofBefore.LeafHash, proofAfter.LeafHash)
	s.Require().Equal(digestBefore.Digest, digestAfter.Digest)
}

// MsgUpdateProfile still replaces the whole profile: it is the way to change
// or drop metadata.
func (s *TxTestSuite) TestUpdateProfile_MsgReplacesMetadata() {
	_, err := s.keeper.UpdateProfile(s.ctx, &types.MsgUpdateProfile{
		Owner: s.owner.String(),
		Name:  "alice",
		Tld:   "epix",
		Profile: types.Profile{
			Avatar:   "a",
			Bio:      "b",
			Metadata: []types.KeyValue{{Key: "twitter", Value: "@alice"}},
		},
	})
	s.Require().NoError(err)

	_, err = s.keeper.UpdateProfile(s.ctx, &types.MsgUpdateProfile{
		Owner:   s.owner.String(),
		Name:    "alice",
		Tld:     "epix",
		Profile: types.Profile{Avatar: "a2", Bio: "b"},
	})
	s.Require().NoError(err)

	profile, found := s.keeper.GetProfileRecord(s.ctx, "epix", "alice")
	s.Require().True(found)
	s.Require().Empty(profile.Metadata)
}
