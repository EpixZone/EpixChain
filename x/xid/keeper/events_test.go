package keeper_test

import (
	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// eventsOf runs fn on a fresh event manager and returns the events of the
// given type it emitted, each as a map of its attributes.
func (s *MsgServerTestSuite) eventsOf(eventType string, fn func()) []map[string]string {
	s.ctx = s.ctx.WithEventManager(sdk.NewEventManager())
	fn()
	var out []map[string]string
	for _, ev := range s.ctx.EventManager().Events() {
		if ev.Type != eventType {
			continue
		}
		attrs := map[string]string{}
		for _, attr := range ev.Attributes {
			attrs[attr.Key] = attr.Value
		}
		out = append(out, attrs)
	}
	return out
}

// A primary name set or cleared as a side effect of a registration or a
// transfer is reported like one set with MsgSetPrimaryName.
func (s *MsgServerTestSuite) TestPrimaryNameEvents_OnRegisterAndTransfer() {
	primary := func(owner sdk.AccAddress, name, tld string) map[string]string {
		return map[string]string{"owner": owner.String(), "name": name, "tld": tld}
	}

	// bob's first name becomes his primary name
	events := s.eventsOf("xid_primary_name_set", func() {
		_, err := s.keeper.RegisterName(s.ctx, xidtestutil.CommitForTest(s.ctx, s.keeper, &types.MsgRegisterName{Owner: s.bob.String(), Name: "bob", Tld: "epix"}))
		s.Require().NoError(err)
	})
	s.Require().Equal([]map[string]string{primary(s.bob, "bob", "epix")}, events)

	// a second name does not change it
	events = s.eventsOf("xid_primary_name_set", func() {
		_, err := s.keeper.RegisterName(s.ctx, xidtestutil.CommitForTest(s.ctx, s.keeper, &types.MsgRegisterName{Owner: s.bob.String(), Name: "bob2", Tld: "epix"}))
		s.Require().NoError(err)
	})
	s.Require().Empty(events)

	// alice gives away her primary name to bob, who has one: hers is cleared
	events = s.eventsOf("xid_primary_name_set", func() {
		_, err := s.keeper.TransferName(s.ctx, &types.MsgTransferName{Owner: s.alice.String(), NewOwner: s.bob.String(), Name: "first", Tld: "epix"})
		s.Require().NoError(err)
	})
	s.Require().Equal([]map[string]string{primary(s.alice, "", "")}, events)

	// bob gives a name that is not his primary name to alice, who has none
	events = s.eventsOf("xid_primary_name_set", func() {
		_, err := s.keeper.TransferName(s.ctx, &types.MsgTransferName{Owner: s.bob.String(), NewOwner: s.alice.String(), Name: "bob2", Tld: "epix"})
		s.Require().NoError(err)
	})
	s.Require().Equal([]map[string]string{primary(s.alice, "bob2", "epix")}, events)
}
