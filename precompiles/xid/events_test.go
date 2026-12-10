package xid_test

import (
	"strings"
	"unicode/utf8"

	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"

	"github.com/cosmos/evm/precompiles/xid"
	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// cosmosEvents runs fn on a fresh event manager and returns what it emitted.
func (s *TxTestSuite) cosmosEvents(fn func()) sdk.Events {
	s.ctx = s.ctx.WithEventManager(sdk.NewEventManager())
	fn()
	return s.ctx.EventManager().Events()
}

// primaryNameSetLogs returns the PrimaryNameSet logs among logs, each as
// (owner, name, tld).
func (s *TxTestSuite) primaryNameSetLogs(logs []*ethtypes.Log) [][3]string {
	event := s.p.Events[xid.EventPrimaryNameSet]
	var out [][3]string
	for _, l := range logs {
		if l.Topics[0] != event.ID {
			continue
		}
		vals, err := event.Inputs.NonIndexed().Unpack(l.Data)
		s.Require().NoError(err)
		out = append(out, [3]string{common.BytesToAddress(l.Topics[1].Bytes()).Hex(), vals[0].(string), vals[1].(string)})
	}
	return out
}

func primaryNameSetEvents(events sdk.Events) [][3]string {
	var out [][3]string
	for _, ev := range events {
		if ev.Type != "xid_primary_name_set" {
			continue
		}
		owner, _ := ev.GetAttribute("owner")
		name, _ := ev.GetAttribute("name")
		tld, _ := ev.GetAttribute("tld")
		out = append(out, [3]string{owner.Value, name.Value, tld.Value})
	}
	return out
}

// A write through the precompile emits the same Cosmos events as the same
// write sent as a Msg. Two fixtures start from the same state. Each step runs
// through the precompile on one and through the Msg server on the other.
func (s *TxTestSuite) TestWrites_EmitTheCosmosEventsOfTheMsgServer() {
	msgSide := new(TxTestSuite)
	msgSide.SetT(s.T())
	msgSide.SetupTest()
	owner := s.owner.String()
	other := common.HexToAddress("0x2222222222222222222222222222222222222222")
	rln := strings.Repeat("0", 63) + "7"

	steps := []struct {
		method string
		args   []interface{}
		msg    func(k types.MsgServer, ctx sdk.Context) error
		want   []string
	}{
		{
			xid.RegisterMethod,
			[]interface{}{"second", "epix"},
			func(k types.MsgServer, ctx sdk.Context) error {
				_, err := k.RegisterName(ctx, xidtestutil.CommitForTest(ctx, msgSide.keeper, &types.MsgRegisterName{Owner: owner, Name: "second", Tld: "epix"}))
				return err
			},
			[]string{"xid_name_registered"},
		},
		{
			xid.UpdateProfileMethod,
			[]interface{}{"alice", "epix", "avatar", "bio"},
			func(k types.MsgServer, ctx sdk.Context) error {
				_, err := k.UpdateProfile(ctx, &types.MsgUpdateProfile{Owner: owner, Name: "alice", Tld: "epix", Profile: types.Profile{Avatar: "avatar", Bio: "bio"}})
				return err
			},
			[]string{"xid_profile_updated"},
		},
		{
			xid.SetDNSRecordMethod,
			[]interface{}{"alice", "epix", uint16(types.DNSRecordTypeA), "1.2.3.4", uint32(300)},
			func(k types.MsgServer, ctx sdk.Context) error {
				_, err := k.SetDNSRecord(ctx, &types.MsgSetDNSRecord{Owner: owner, Name: "alice", Tld: "epix", Record: types.DNSRecord{RecordType: types.DNSRecordTypeA, Value: "1.2.3.4", Ttl: 300}})
				return err
			},
			[]string{"xid_dns_record_set"},
		},
		{
			xid.DeleteDNSRecordMethod,
			[]interface{}{"alice", "epix", uint16(types.DNSRecordTypeA)},
			func(k types.MsgServer, ctx sdk.Context) error {
				_, err := k.DeleteDNSRecord(ctx, &types.MsgDeleteDNSRecord{Owner: owner, Name: "alice", Tld: "epix", RecordType: types.DNSRecordTypeA})
				return err
			},
			[]string{"xid_dns_record_deleted"},
		},
		{
			xid.LinkIdentityMethod,
			[]interface{}{"alice", "epix", xidtestutil.TestIdentityAddress("identity"), "label", ""},
			func(k types.MsgServer, ctx sdk.Context) error {
				_, err := k.LinkIdentity(ctx, xidtestutil.SignLinkForTest(ctx.ChainID(), &types.MsgLinkIdentity{Owner: owner, Name: "alice", Tld: "epix", Identity: types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("identity"), Label: "label"}}))
				return err
			},
			[]string{"xid_identity_linked", "xid_content_root_updated"},
		},
		{
			xid.UnlinkIdentityMethod,
			[]interface{}{"alice", "epix", xidtestutil.TestIdentityAddress("identity")},
			func(k types.MsgServer, ctx sdk.Context) error {
				_, err := k.UnlinkIdentity(ctx, &types.MsgUnlinkIdentity{Owner: owner, Name: "alice", Tld: "epix", Address: xidtestutil.TestIdentityAddress("identity")})
				return err
			},
			[]string{"xid_identity_unlinked", "xid_content_root_updated"},
		},
		{
			xid.RemoveIdentityMethod,
			[]interface{}{"alice", "epix", xidtestutil.TestIdentityAddress("identity")},
			func(k types.MsgServer, ctx sdk.Context) error {
				_, err := k.RemoveIdentity(ctx, &types.MsgRemoveIdentity{Owner: owner, Name: "alice", Tld: "epix", Address: xidtestutil.TestIdentityAddress("identity")})
				return err
			},
			[]string{"xid_identity_removed"},
		},
		{
			xid.LinkIdentityMethod,
			[]interface{}{"alice", "epix", xidtestutil.TestIdentityAddress("rln"), "label", rln},
			func(k types.MsgServer, ctx sdk.Context) error {
				_, err := k.LinkIdentity(ctx, xidtestutil.SignLinkForTest(ctx.ChainID(), &types.MsgLinkIdentity{Owner: owner, Name: "alice", Tld: "epix", Identity: types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("rln"), Label: "label", RlnCommitment: rln}}))
				return err
			},
			[]string{"xid_identity_linked", "xid_rln_commitment_set"},
		},
		{
			xid.LinkIdentityMethod,
			[]interface{}{"alice", "epix", xidtestutil.TestIdentityAddress("rln"), "renamed", ""},
			func(k types.MsgServer, ctx sdk.Context) error {
				_, err := k.LinkIdentity(ctx, xidtestutil.SignLinkForTest(ctx.ChainID(), &types.MsgLinkIdentity{Owner: owner, Name: "alice", Tld: "epix", Identity: types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("rln"), Label: "renamed"}}))
				return err
			},
			[]string{"xid_identity_linked", "xid_rln_commitment_set"},
		},
		{
			xid.LinkIdentityMethod,
			[]interface{}{"alice", "epix", xidtestutil.TestIdentityAddress("rln"), "renamed", rln},
			func(k types.MsgServer, ctx sdk.Context) error {
				_, err := k.LinkIdentity(ctx, xidtestutil.SignLinkForTest(ctx.ChainID(), &types.MsgLinkIdentity{Owner: owner, Name: "alice", Tld: "epix", Identity: types.LinkedIdentity{Address: xidtestutil.TestIdentityAddress("rln"), Label: "renamed", RlnCommitment: rln}}))
				return err
			},
			[]string{"xid_identity_linked", "xid_rln_commitment_set"},
		},
		{
			xid.UnlinkIdentityMethod,
			[]interface{}{"alice", "epix", xidtestutil.TestIdentityAddress("rln")},
			func(k types.MsgServer, ctx sdk.Context) error {
				_, err := k.UnlinkIdentity(ctx, &types.MsgUnlinkIdentity{Owner: owner, Name: "alice", Tld: "epix", Address: xidtestutil.TestIdentityAddress("rln")})
				return err
			},
			[]string{"xid_identity_unlinked", "xid_rln_commitment_set"},
		},
		{
			xid.SetPrimaryNameMethod,
			[]interface{}{"second", "epix"},
			func(k types.MsgServer, ctx sdk.Context) error {
				_, err := k.SetPrimaryName(ctx, &types.MsgSetPrimaryName{Owner: owner, Name: "second", Tld: "epix"})
				return err
			},
			[]string{"xid_primary_name_set"},
		},
		{
			xid.TransferNameMethod,
			[]interface{}{"second", "epix", other},
			func(k types.MsgServer, ctx sdk.Context) error {
				_, err := k.TransferName(ctx, &types.MsgTransferName{Owner: owner, NewOwner: sdk.AccAddress(other.Bytes()).String(), Name: "second", Tld: "epix"})
				return err
			},
			[]string{"xid_name_transferred", "xid_primary_name_set"},
		},
	}
	for _, step := range steps {
		viaPrecompile := s.cosmosEvents(func() {
			s.Require().NoError(s.call(step.method, step.args...), step.method)
		})
		viaMsg := msgSide.cosmosEvents(func() {
			s.Require().NoError(step.msg(msgSide.keeper, msgSide.ctx), step.method)
		})
		s.Require().Equal(viaMsg, viaPrecompile, step.method)

		emitted := map[string]bool{}
		for _, ev := range viaPrecompile {
			emitted[ev.Type] = true
		}
		for _, want := range step.want {
			s.Require().True(emitted[want], "%s must emit %s", step.method, want)
		}
	}
}

// register makes a first name the caller's primary name, and says so: a
// PrimaryNameSet log and xid_primary_name_set. A later name changes nothing.
func (s *TxTestSuite) TestRegister_ReportsThePrimaryNameItSets() {
	bob := common.HexToAddress("0x3333333333333333333333333333333333333333")
	s.caller = bob
	s.stateDB.logs = nil

	events := s.cosmosEvents(func() {
		s.Require().NoError(s.call(xid.RegisterMethod, "bob", "epix"))
	})
	_, name, found := s.keeper.GetPrimaryNameEntry(s.ctx, sdk.AccAddress(bob.Bytes()))
	s.Require().True(found)
	s.Require().Equal("bob", name)

	s.Require().Len(s.stateDB.logs, 2)
	s.Require().Equal(s.p.Events[xid.EventNameRegistered].ID, s.stateDB.logs[0].Topics[0])
	s.Require().Equal([][3]string{{bob.Hex(), "bob", "epix"}}, s.primaryNameSetLogs(s.stateDB.logs))
	s.Require().Equal([][3]string{{sdk.AccAddress(bob.Bytes()).String(), "bob", "epix"}}, primaryNameSetEvents(events))

	s.stateDB.logs = nil
	events = s.cosmosEvents(func() {
		s.Require().NoError(s.call(xid.RegisterMethod, "bob2", "epix"))
	})
	s.Require().Len(s.stateDB.logs, 1, "a second name is not a primary name change")
	s.Require().Empty(primaryNameSetEvents(events))
}

// transferName clears the caller's primary name when it is the transferred
// name, and makes the name the new owner's primary name when they have none.
// Both are reported: the cleared one with an empty name and TLD, which is what
// getPrimaryName returns for that account afterwards.
func (s *TxTestSuite) TestTransferName_ReportsPrimaryNameChanges() {
	alice := s.caller
	carol := common.HexToAddress("0x4444444444444444444444444444444444444444")
	carolAcc := sdk.AccAddress(carol.Bytes())
	s.Require().NoError(s.call(xid.RegisterMethod, "spare", "epix"))

	// alice.epix is alice's primary name and carol has none.
	s.stateDB.logs = nil
	events := s.cosmosEvents(func() {
		s.Require().NoError(s.call(xid.TransferNameMethod, "alice", "epix", carol))
	})
	_, _, found := s.keeper.GetPrimaryNameEntry(s.ctx, s.owner)
	s.Require().False(found)
	_, name, found := s.keeper.GetPrimaryNameEntry(s.ctx, carolAcc)
	s.Require().True(found)
	s.Require().Equal("alice", name)

	s.Require().Equal(s.p.Events[xid.EventNameTransferred].ID, s.stateDB.logs[0].Topics[0])
	s.Require().Equal([][3]string{
		{alice.Hex(), "", ""},
		{carol.Hex(), "alice", "epix"},
	}, s.primaryNameSetLogs(s.stateDB.logs))
	s.Require().Equal([][3]string{
		{s.owner.String(), "", ""},
		{carolAcc.String(), "alice", "epix"},
	}, primaryNameSetEvents(events))

	method := s.p.Methods[xid.GetPrimaryNameMethod]
	bz, err := s.p.GetPrimaryName(s.ctx, &method, []interface{}{alice})
	s.Require().NoError(err)
	out, err := method.Outputs.Unpack(bz)
	s.Require().NoError(err)
	s.Require().Equal([]interface{}{"", ""}, out)

	// spare.epix is not alice's primary name and carol has one now: the
	// transfer changes no primary name and reports none.
	s.stateDB.logs = nil
	events = s.cosmosEvents(func() {
		s.Require().NoError(s.call(xid.TransferNameMethod, "spare", "epix", carol))
	})
	s.Require().Len(s.stateDB.logs, 1)
	s.Require().Empty(primaryNameSetEvents(events))
}

// A record linked on v0.7.5 with an address that is not valid UTF-8 is
// stored under the key of the raw bytes, with the address rewritten by the
// JSON encoder. An unlink or remove names it by the raw bytes. The Cosmos
// events must carry the stored address: an event attribute that is not valid
// UTF-8 is refused by clients that decode events with the standard protobuf
// library.
func (s *TxTestSuite) TestUnlinkAndRemove_EventsCarryTheStoredAddress() {
	// ImportLinkedIdentityEntry writes what the old binary wrote: the same
	// key and the same JSON, with no UTF-8 check.
	const raw = "epix1x\xff"
	s.Require().NoError(s.keeper.ImportLinkedIdentityEntry(s.ctx, "epix", "alice",
		types.LinkedIdentity{Address: raw, Label: "old", Active: true}))

	all := s.keeper.GetAllLinkedIdentities(s.ctx, "epix", "alice")
	s.Require().Len(all, 1)
	stored := all[0].Address
	s.Require().True(utf8.ValidString(stored))
	s.Require().NotEqual(raw, stored)

	addresses := func(events sdk.Events, eventType string) []string {
		var out []string
		for _, ev := range events {
			if ev.Type != eventType {
				continue
			}
			attr, ok := ev.GetAttribute("address")
			s.Require().True(ok)
			out = append(out, attr.Value)
		}
		return out
	}

	unlinkEvents := s.cosmosEvents(func() {
		s.Require().NoError(s.call(xid.UnlinkIdentityMethod, "alice", "epix", raw))
	})
	s.Require().Equal([]string{stored}, addresses(unlinkEvents, "xid_identity_unlinked"))

	removeEvents := s.cosmosEvents(func() {
		s.Require().NoError(s.call(xid.RemoveIdentityMethod, "alice", "epix", raw))
	})
	s.Require().Equal([]string{stored}, addresses(removeEvents, "xid_identity_removed"))
}
