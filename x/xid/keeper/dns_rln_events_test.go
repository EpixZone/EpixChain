package keeper_test

import (
	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"
)

// A name holds one DNS record per type, so the events of a set and of a
// delete have to say which type they are about.
func (s *MsgServerTestSuite) TestDNSEvents_NameTheRecordType() {
	owner := s.alice.String()
	set := func(recordType uint32, value string, ttl uint32) []map[string]string {
		return s.eventsOf("xid_dns_record_set", func() {
			_, err := s.keeper.SetDNSRecord(s.ctx, &types.MsgSetDNSRecord{
				Owner: owner, Name: "first", Tld: "epix",
				Record: types.DNSRecord{RecordType: recordType, Value: value, Ttl: ttl},
			})
			s.Require().NoError(err)
		})
	}
	del := func(recordType uint32) []map[string]string {
		return s.eventsOf("xid_dns_record_deleted", func() {
			_, err := s.keeper.DeleteDNSRecord(s.ctx, &types.MsgDeleteDNSRecord{Owner: owner, Name: "first", Tld: "epix", RecordType: recordType})
			s.Require().NoError(err)
		})
	}

	s.Require().Equal([]map[string]string{
		{"name": "first.epix", "value": "1.2.3.4", "record_type": "1", "ttl": "300"},
	}, set(types.DNSRecordTypeA, "1.2.3.4", 300))
	s.Require().Equal([]map[string]string{
		{"name": "first.epix", "value": "hello", "record_type": "16", "ttl": "0"},
	}, set(types.DNSRecordTypeTXT, "hello", 0))

	s.Require().Equal([]map[string]string{{"name": "first.epix", "record_type": "16"}}, del(types.DNSRecordTypeTXT))
	s.Require().Equal([]map[string]string{{"name": "first.epix", "record_type": "1"}}, del(types.DNSRecordTypeA))
}

// Every change of an identity's RLN commitment is reported with
// xid_rln_commitment_set, whichever message causes it: a link, a re-link, a
// set, an unlink and a transfer.
func (s *MsgServerTestSuite) TestRlnCommitmentEvents_FollowEveryChange() {
	owner := s.alice.String()
	device := xidtestutil.TestIdentityAddress("device")
	c1, c2, c3 := commitment("1"), commitment("2"), commitment("3")

	link := func(address, rln string) (linked, set []map[string]string) {
		set = s.eventsOf("xid_rln_commitment_set", func() {
			_, err := s.keeper.LinkIdentity(s.ctx, xidtestutil.SignLinkForTest(s.ctx.ChainID(), &types.MsgLinkIdentity{
				Owner: owner, Name: "first", Tld: "epix",
				Identity: types.LinkedIdentity{Address: address, Label: "label", RlnCommitment: rln},
			}))
			s.Require().NoError(err)
		})
		for _, ev := range s.ctx.EventManager().Events() {
			if ev.Type == "xid_identity_linked" {
				attr, ok := ev.GetAttribute("rln_commitment")
				s.Require().True(ok, "xid_identity_linked carries rln_commitment")
				linked = append(linked, map[string]string{"rln_commitment": attr.Value})
			}
		}
		return linked, set
	}
	changed := func(address, commitment, previous string) []map[string]string {
		return []map[string]string{{
			"name": "first.epix", "address": address, "commitment": commitment, "previous_commitment": previous,
		}}
	}

	// a first link with a commitment
	linked, set := link(device, c1)
	s.Require().Equal([]map[string]string{{"rln_commitment": c1}}, linked)
	s.Require().Equal(changed(device, c1, ""), set)

	// a re-link with the same commitment changes nothing
	linked, set = link(device, c1)
	s.Require().Equal([]map[string]string{{"rln_commitment": c1}}, linked)
	s.Require().Empty(set)

	// a re-link with another commitment releases the first
	_, set = link(device, c2)
	s.Require().Equal(changed(device, c2, c1), set)

	// a re-link without a commitment releases it
	linked, set = link(device, "")
	s.Require().Equal([]map[string]string{{"rln_commitment": ""}}, linked)
	s.Require().Equal(changed(device, "", c2), set)

	// a link without a commitment is not a commitment change
	_, set = link(xidtestutil.TestIdentityAddress("plain"), "")
	s.Require().Empty(set)

	// MsgSetRlnCommitment
	set = s.eventsOf("xid_rln_commitment_set", func() {
		_, err := s.keeper.SetRlnCommitment(s.ctx, &types.MsgSetRlnCommitment{Owner: owner, Name: "first", Tld: "epix", Address: device, Commitment: c3})
		s.Require().NoError(err)
	})
	s.Require().Equal(changed(device, c3, ""), set)

	// an unlink releases the commitment
	set = s.eventsOf("xid_rln_commitment_set", func() {
		_, err := s.keeper.UnlinkIdentity(s.ctx, &types.MsgUnlinkIdentity{Owner: owner, Name: "first", Tld: "epix", Address: device})
		s.Require().NoError(err)
	})
	s.Require().Equal(changed(device, "", c3), set)

	// an unlink of an identity without a commitment reports none
	set = s.eventsOf("xid_rln_commitment_set", func() {
		_, err := s.keeper.UnlinkIdentity(s.ctx, &types.MsgUnlinkIdentity{Owner: owner, Name: "first", Tld: "epix", Address: xidtestutil.TestIdentityAddress("plain")})
		s.Require().NoError(err)
	})
	s.Require().Empty(set)

	// a transfer revokes the active identities, which releases theirs
	_, set = link(device, c1)
	s.Require().Equal(changed(device, c1, ""), set)
	set = s.eventsOf("xid_rln_commitment_set", func() {
		_, err := s.keeper.TransferName(s.ctx, &types.MsgTransferName{Owner: owner, NewOwner: s.bob.String(), Name: "first", Tld: "epix"})
		s.Require().NoError(err)
	})
	s.Require().Equal(changed(device, "", c1), set)

	roster, err := s.keeper.RlnRoster(s.ctx, &types.QueryRlnRosterRequest{})
	s.Require().NoError(err)
	s.Require().Empty(roster.Entries)
}
