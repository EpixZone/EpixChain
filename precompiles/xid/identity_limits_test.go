package xid_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/ethereum/go-ethereum/common"

	"github.com/cosmos/evm/precompiles/xid"
	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
)

// --- Linked identity limits and removeIdentity ------------------------------

func (s *TxTestSuite) reverseResolveByIdentity(address string) (string, string, bool) {
	method := s.p.Methods[xid.ReverseResolveByIdentityMethod]
	bz, err := s.p.ReverseResolveByIdentity(s.ctx, &method, []interface{}{address})
	s.Require().NoError(err)
	out, err := method.Outputs.Unpack(bz)
	s.Require().NoError(err)
	return out[0].(string), out[1].(string), out[2].(bool)
}

func (s *TxTestSuite) linkedAddresses() []string {
	method := s.p.Methods[xid.GetLinkedIdentitiesMethod]
	bz, err := s.p.GetLinkedIdentities(s.ctx, &method, []interface{}{"alice", "epix"})
	s.Require().NoError(err)
	out, err := method.Outputs.Unpack(bz)
	s.Require().NoError(err)
	return out[0].([]string)
}

func (s *TxTestSuite) requireProofFolds(name string) {
	digest, found := s.keeper.GetStateDigest(s.ctx)
	s.Require().True(found)
	res, err := s.keeper.ResolveWithProof(s.ctx, &types.QueryResolveWithProofRequest{Name: name, Tld: "epix"})
	s.Require().NoError(err)
	pre, err := hex.DecodeString(res.LeafPreimage)
	s.Require().NoError(err)
	leaf := sha256.Sum256(pre)
	s.Require().Equal(hex.EncodeToString(leaf[:]), res.Proof.LeafHash)
	node := leaf[:]
	idx := res.Proof.LeafIndex
	for _, siblingHex := range res.Proof.Siblings {
		sibling, err := hex.DecodeString(siblingHex)
		s.Require().NoError(err)
		var pair []byte
		if idx%2 == 0 {
			pair = append(append(pair, node...), sibling...)
		} else {
			pair = append(append(pair, sibling...), node...)
		}
		sum := sha256.Sum256(pair)
		node = sum[:]
		idx /= 2
	}
	s.Require().Equal(digest.Digest, hex.EncodeToString(node), "proof of %s does not reach the digest", name)
}

func (s *TxTestSuite) TestRemoveIdentity_ABI() {
	method, ok := s.p.Methods[xid.RemoveIdentityMethod]
	s.Require().True(ok, "removeIdentity is in the ABI")
	unlink := s.p.Methods[xid.UnlinkIdentityMethod]
	s.Require().Equal(len(unlink.Inputs), len(method.Inputs))
	for i := range unlink.Inputs {
		s.Require().Equal(unlink.Inputs[i].Name, method.Inputs[i].Name)
		s.Require().Equal(unlink.Inputs[i].Type.String(), method.Inputs[i].Type.String())
	}
	s.Require().Equal(unlink.Outputs[0].Type.String(), method.Outputs[0].Type.String())
	s.Require().Equal("removeIdentity(string,string,string)", method.Sig)
	s.Require().True(s.p.IsTransaction(&method))

	event, ok := s.p.Events[xid.EventIdentityRemoved]
	s.Require().True(ok, "IdentityRemoved is in the ABI")
	s.Require().Equal("IdentityRemoved(string,string,string)", event.Sig)
}

func (s *TxTestSuite) TestLinkIdentity_SizeLimits() {
	err := s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("identity"), strings.Repeat("l", types.MaxIdentityLabelLength+1), "")
	s.Require().ErrorIs(err, types.ErrInvalidIdentity)
	s.Require().ErrorContains(err, "identity label is too long")

	err = s.call(xid.LinkIdentityMethod, "alice", "epix", strings.Repeat("a", types.MaxIdentityAddressLength+1), "label", "")
	s.Require().ErrorIs(err, types.ErrInvalidIdentity)
	s.Require().ErrorContains(err, "identity address is too long")
	s.Require().Empty(s.keeper.GetAllLinkedIdentities(s.ctx, "epix", "alice"))

	// A linked address is always a 43 character identity address now (it
	// must sign the link), so only the label is tried at its limit.
	err = s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("x"), strings.Repeat("l", types.MaxIdentityLabelLength), "")
	s.Require().NoError(err)
}

func (s *TxTestSuite) TestLinkIdentity_Cap() {
	for i := 0; i < types.MaxLinkedIdentitiesPerName; i++ {
		s.Require().NoError(s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress(fmt.Sprintf("id%02d", i)), "device", ""))
	}
	s.Require().NoError(s.call(xid.UnlinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("id00")))

	err := s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("extra"), "device", "")
	s.Require().ErrorIs(err, types.ErrTooManyLinkedIdentities)
	s.Require().ErrorContains(err, "too many linked identities")

	// Re-linking an existing record (label update, re-activation) is allowed.
	s.Require().NoError(s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("id05"), "renamed", ""))
	s.Require().NoError(s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("id00"), "back", ""))

	// Unlink then remove frees a slot.
	s.Require().NoError(s.call(xid.UnlinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("id07")))
	s.Require().NoError(s.call(xid.RemoveIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("id07")))
	s.Require().NoError(s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("extra"), "device", ""))
	s.Require().Len(s.linkedAddresses(), types.MaxLinkedIdentitiesPerName)
}

func (s *TxTestSuite) TestRemoveIdentity() {
	s.Require().NoError(s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("phone"), "phone", strings.Repeat("0", 63)+"7"))
	s.Require().NoError(s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("laptop"), "laptop", ""))

	err := s.call(xid.RemoveIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("phone"))
	s.Require().ErrorIs(err, types.ErrIdentityNotRevoked)
	s.Require().ErrorContains(err, "identity is not revoked")

	err = s.call(xid.RemoveIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("missing"))
	s.Require().ErrorIs(err, types.ErrIdentityNotFound)

	// An empty address is not refused as such: there is just no such record.
	err = s.call(xid.RemoveIdentityMethod, "alice", "epix", "")
	s.Require().ErrorIs(err, types.ErrIdentityNotFound)

	s.Require().NoError(s.call(xid.UnlinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("phone")))

	// Only the owner.
	owner := s.caller
	s.caller = common.HexToAddress("0x2222222222222222222222222222222222222222")
	err = s.call(xid.RemoveIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("phone"))
	s.Require().ErrorContains(err, "caller is not the owner")
	s.caller = owner
	s.Require().Contains(s.linkedAddresses(), xidtestutil.TestIdentityAddress("phone"))

	logs := len(s.stateDB.logs)
	s.Require().NoError(s.call(xid.RemoveIdentityMethod, "Alice", "EPIX", xidtestutil.TestIdentityAddress("phone")))

	// One IdentityRemoved log, and no content root change.
	s.Require().Len(s.stateDB.logs, logs+1)
	event := s.p.Events[xid.EventIdentityRemoved]
	l := s.stateDB.logs[logs]
	s.Require().Equal(event.ID, l.Topics[0])
	vals, err := event.Inputs.NonIndexed().Unpack(l.Data)
	s.Require().NoError(err)
	s.Require().Equal([]interface{}{"alice", "epix", xidtestutil.TestIdentityAddress("phone")}, vals)

	s.Require().NotContains(s.linkedAddresses(), xidtestutil.TestIdentityAddress("phone"))
	s.Require().Contains(s.linkedAddresses(), xidtestutil.TestIdentityAddress("laptop"))

	_, _, found := s.reverseResolveByIdentity(xidtestutil.TestIdentityAddress("phone"))
	s.Require().False(found, "a removed identity does not reverse resolve")
	name, tld, found := s.reverseResolveByIdentity(xidtestutil.TestIdentityAddress("laptop"))
	s.Require().True(found)
	s.Require().Equal("alice", name)
	s.Require().Equal("epix", tld)

	res, err := s.keeper.RlnRoster(s.ctx, &types.QueryRlnRosterRequest{})
	s.Require().NoError(err)
	s.Require().Empty(res.Entries)

	s.requireProofFolds("alice")

	// The address stays bound to alice.epix: another name cannot link it, but
	// alice.epix can link it again as a new identity.
	s.Require().NoError(s.call(xid.RegisterMethod, "other", "epix"))
	err = s.call(xid.LinkIdentityMethod, "other", "epix", xidtestutil.TestIdentityAddress("phone"), "phone", "")
	s.Require().ErrorIs(err, types.ErrIdentityAlreadyLinked)

	s.ctx = s.ctx.WithBlockHeight(s.ctx.BlockHeight() + 5)
	s.Require().NoError(s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("phone"), "phone 2", ""))
	id, found := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", xidtestutil.TestIdentityAddress("phone"))
	s.Require().True(found)
	s.Require().True(id.Active)
	s.Require().Zero(id.RevokedAt)
	s.Require().Zero(id.RevokedAtTime)
	_, _, found = s.reverseResolveByIdentity(xidtestutil.TestIdentityAddress("phone"))
	s.Require().True(found)
	s.requireProofFolds("alice")
	s.requireProofFolds("other")
}

// Linking at 31 records costs a little more than linking at 0, because the
// content root and the leaf read every record. The cap bounds this.
func (s *TxTestSuite) TestLinkIdentity_GasAtTheCap() {
	gasFor := func(address string) uint64 {
		base := s.ctx
		s.ctx = base.WithGasMeter(storetypes.NewInfiniteGasMeter())
		s.Require().NoError(s.call(xid.LinkIdentityMethod, "alice", "epix", address, "a device label", ""))
		used := s.ctx.GasMeter().GasConsumed()
		s.ctx = base
		return used
	}

	first := gasFor(xidtestutil.TestIdentityAddress("first"))
	for i := 1; i < types.MaxLinkedIdentitiesPerName-1; i++ {
		s.Require().NoError(s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress(fmt.Sprintf("number%02d", i)), "a device label", ""))
	}
	s.Require().Len(s.linkedAddresses(), types.MaxLinkedIdentitiesPerName-1)
	base := s.ctx
	s.ctx = base.WithGasMeter(storetypes.NewInfiniteGasMeter())
	s.keeper.CountLinkedIdentities(s.ctx, "epix", "alice")
	countGas := s.ctx.GasMeter().GasConsumed()
	s.ctx = base
	last := gasFor(xidtestutil.TestIdentityAddress("last"))
	s.T().Logf("linkIdentity KV gas: %d at 0 records, %d at 31 records (the cap check is %d of it)", first, last, countGas)
	s.Require().Less(last, uint64(500_000), "link at 31 records should stay modest")

	err := s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("qyoneover"), "a device label", "")
	s.Require().ErrorIs(err, types.ErrTooManyLinkedIdentities)
}

// transferName revokes the name's active identities and logs each one as
// unlinkIdentity would, followed by the new (empty) content root and the
// primary name the caller lost. The cap of
// 32 records bounds the work: this measures the KV gas of the largest case,
// every record active, with a label of the maximum length and an RLN
// commitment (identity addresses are always 43 characters).
func (s *TxTestSuite) TestTransferName_RevokesIdentitiesAndGasAtTheCap() {
	transferGas := func(name string) uint64 {
		base := s.ctx
		s.ctx = base.WithGasMeter(storetypes.NewInfiniteGasMeter())
		s.Require().NoError(s.call(xid.TransferNameMethod, name, "epix", common.HexToAddress("0x2222222222222222222222222222222222222222")))
		used := s.ctx.GasMeter().GasConsumed()
		s.ctx = base
		return used
	}

	s.Require().NoError(s.call(xid.RegisterMethod, "plain", "epix"))
	plain := transferGas("plain")

	addresses := make([]string, 0, types.MaxLinkedIdentitiesPerName)
	for i := 0; i < types.MaxLinkedIdentitiesPerName; i++ {
		address := xidtestutil.TestIdentityAddress(fmt.Sprintf("identity%02d", i))
		label := strings.Repeat("l", types.MaxIdentityLabelLength)
		// The 32 little-endian bytes of the field element i+1.
		rln := fmt.Sprintf("%02x", i+1) + strings.Repeat("0", 62)
		s.Require().NoError(s.call(xid.LinkIdentityMethod, "alice", "epix", address, label, rln))
		addresses = append(addresses, address)
	}
	logs := len(s.stateDB.logs)
	full := transferGas("alice")
	s.T().Logf("transferName KV gas: %d without identities, %d with %d active identities of the maximum size",
		plain, full, types.MaxLinkedIdentitiesPerName)
	s.Require().Less(full, uint64(2_000_000), "a transfer at the identity cap should stay far below the per-tx gas cap")

	// NameTransferred, one IdentityUnlinked per identity, ContentRootUpdated,
	// and PrimaryNameSet with an empty name for the caller, whose primary
	// name this was. The new owner already has one ("plain").
	newLogs := s.stateDB.logs[logs:]
	s.Require().Len(newLogs, 1+types.MaxLinkedIdentitiesPerName+2)
	primarySet := s.p.Events[xid.EventPrimaryNameSet]
	cleared := newLogs[len(newLogs)-1]
	s.Require().Equal(primarySet.ID, cleared.Topics[0])
	s.Require().Equal(common.BytesToHash(s.caller.Bytes()), cleared.Topics[1])
	clearedVals, err := primarySet.Inputs.NonIndexed().Unpack(cleared.Data)
	s.Require().NoError(err)
	s.Require().Equal([]interface{}{"", ""}, clearedVals)
	newLogs = newLogs[:len(newLogs)-1]
	s.Require().Equal(s.p.Events[xid.EventNameTransferred].ID, newLogs[0].Topics[0])
	unlinked := s.p.Events[xid.EventIdentityUnlinked]
	var logged []string
	for _, l := range newLogs[1 : len(newLogs)-1] {
		s.Require().Equal(unlinked.ID, l.Topics[0])
		vals, err := unlinked.Inputs.NonIndexed().Unpack(l.Data)
		s.Require().NoError(err)
		s.Require().Equal("alice", vals[0])
		s.Require().Equal("epix", vals[1])
		logged = append(logged, vals[2].(string))
	}
	s.Require().ElementsMatch(addresses, logged)
	rootUpdated := s.p.Events[xid.EventContentRootUpdated]
	last := newLogs[len(newLogs)-1]
	s.Require().Equal(rootUpdated.ID, last.Topics[0])
	vals, err := rootUpdated.Inputs.NonIndexed().Unpack(last.Data)
	s.Require().NoError(err)
	s.Require().Equal("", vals[2])

	// Every record is revoked, the roster is empty, and the proof still folds.
	for _, identity := range s.keeper.GetAllLinkedIdentities(s.ctx, "epix", "alice") {
		s.Require().False(identity.Active)
		s.Require().Empty(identity.RlnCommitment)
	}
	roster, err := s.keeper.RlnRoster(s.ctx, &types.QueryRlnRosterRequest{})
	s.Require().NoError(err)
	s.Require().Empty(roster.Entries)
	s.requireProofFolds("alice")
	record, _ := s.keeper.GetNameRecord(s.ctx, "epix", "alice")
	s.Require().NotEqual(s.owner.String(), record.Owner)
}
