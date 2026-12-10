package xid_test

import (
	"bytes"
	"crypto/sha256"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"

	"github.com/cosmos/evm/precompiles/xid"
	xidtestutil "github.com/cosmos/evm/x/xid/testutil"
	"github.com/cosmos/evm/x/xid/types"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// exec packs args, runs the precompile through Execute (ABI decoding and
// dispatch included) as s.caller, and unpacks the outputs.
func (s *TxTestSuite) exec(methodName string, readOnly bool, args ...interface{}) ([]interface{}, error) {
	input, err := s.p.Pack(methodName, args...)
	s.Require().NoError(err)
	contract := s.contract()
	contract.Input = input
	bz, err := s.p.Execute(s.ctx, s.stateDB, contract, readOnly)
	if err != nil {
		return nil, err
	}
	return s.p.Methods[methodName].Outputs.Unpack(bz)
}

// solidityCommitment is the commitment as a contract computes it:
// sha256(abi.encodePacked(name, bytes1(0), tld, bytes1(0), owner, secret)).
func solidityCommitment(name, tld string, owner common.Address, secret [32]byte) [32]byte {
	var packed bytes.Buffer
	packed.WriteString(name)
	packed.WriteByte(0)
	packed.WriteString(tld)
	packed.WriteByte(0)
	packed.Write(owner.Bytes())
	packed.Write(secret[:])
	return sha256.Sum256(packed.Bytes())
}

func (s *TxTestSuite) TestCommitThenRegister() {
	var secret [32]byte
	copy(secret[:], bytes.Repeat([]byte{9}, 32))
	commitment := solidityCommitment("carol", "epix", s.caller, secret)
	var keeperSide [32]byte
	copy(keeperSide[:], types.ComputeNameCommitment("carol", "epix", s.caller.Bytes(), secret[:]))
	s.Require().Equal(commitment, keeperSide, "the keeper hashes what a contract hashes")

	s.ctx = s.ctx.WithBlockHeight(50)
	s.stateDB.logs = nil
	_, err := s.exec(xid.CommitNameMethod, false, commitment)
	s.Require().NoError(err)
	s.Require().Len(s.stateDB.logs, 1)
	s.Require().Equal(s.p.Events[xid.EventNameCommitted].ID, s.stateDB.logs[0].Topics[0])

	out, err := s.exec(xid.GetNameCommitMethod, true, s.caller, commitment)
	s.Require().NoError(err)
	s.Require().Equal([]interface{}{uint64(50), uint64(51), uint64(50) + types.NameCommitMaxAgeBlocks}, out)

	// Same block: too new.
	_, err = s.exec(xid.RegisterMethod, false, "carol", "epix", secret)
	s.Require().ErrorIs(err, types.ErrNameCommitTooNew)

	s.ctx = s.ctx.WithBlockHeight(51)
	// Another account cannot reveal it.
	alice := s.caller
	s.caller = common.HexToAddress("0x4444444444444444444444444444444444444444")
	_, err = s.exec(xid.RegisterMethod, false, "carol", "epix", secret)
	s.Require().ErrorIs(err, types.ErrNameCommitNotFound)
	s.caller = alice

	_, err = s.exec(xid.RegisterMethod, false, "Carol", "EPIX", secret)
	s.Require().NoError(err, "mixed case is lowercased before the commitment is checked")
	s.Require().True(s.keeper.HasNameRecord(s.ctx, "epix", "carol"))

	out, err = s.exec(xid.GetNameCommitMethod, true, s.caller, commitment)
	s.Require().NoError(err)
	s.Require().Equal([]interface{}{uint64(0), uint64(0), uint64(0)}, out, "the commitment is used up")
}

func (s *TxTestSuite) TestLinkIdentity_ThroughExecuteNeedsTheProof() {
	id := xidtestutil.NewTestIdentity("exec-phone")
	owner := sdk.AccAddress(s.caller.Bytes()).String()

	_, err := s.exec(xid.LinkIdentityMethod, false, "alice", "epix", id.Address, "phone", "", []byte{})
	s.Require().ErrorIs(err, types.ErrInvalidIdentityProof)
	_, err = s.exec(xid.LinkIdentityMethod, false, "alice", "epix", id.Address, "phone", "",
		id.LinkProof(s.ctx.ChainID(), "alice", "epix", "epix1someoneelse"))
	s.Require().ErrorIs(err, types.ErrInvalidIdentityProof)

	_, err = s.exec(xid.LinkIdentityMethod, false, "alice", "epix", id.Address, "phone", "",
		id.LinkProof(s.ctx.ChainID(), "alice", "epix", owner))
	s.Require().NoError(err)
	_, found := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", id.Address)
	s.Require().True(found)
}

func (s *TxTestSuite) TestSetRlnCommitment() {
	id := xidtestutil.NewTestIdentity("rln-phone")
	s.Require().NoError(s.call(xid.LinkIdentityMethod, "alice", "epix", id.Address, "phone", ""))
	rln := strings.Repeat("0", 63) + "5"

	s.stateDB.logs = nil
	_, err := s.exec(xid.SetRlnCommitmentMethod, false, "Alice", "epix", id.Address, rln)
	s.Require().NoError(err)
	linked, _ := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", id.Address)
	s.Require().Equal(rln, linked.RlnCommitment)
	s.Require().Len(s.stateDB.logs, 1)
	s.Require().Equal(s.p.Events[xid.EventRlnCommitmentSet].ID, s.stateDB.logs[0].Topics[0])

	_, err = s.exec(xid.SetRlnCommitmentMethod, false, "alice", "epix", id.Address, "zz")
	s.Require().ErrorIs(err, types.ErrInvalidRlnCommitment)

	// Only the owner.
	s.caller = common.HexToAddress("0x4444444444444444444444444444444444444444")
	_, err = s.exec(xid.SetRlnCommitmentMethod, false, "alice", "epix", id.Address, "")
	s.Require().ErrorContains(err, "caller is not the owner")

	// A view call cannot write.
	_, err = s.exec(xid.SetRlnCommitmentMethod, true, "alice", "epix", id.Address, "")
	s.Require().Error(err)
}

func (s *TxTestSuite) TestGetNamesByOwner_Pages() {
	for _, n := range []string{"bbb", "ccc", "ddd"} {
		s.Require().NoError(s.call(xid.RegisterMethod, n, "epix"))
	}
	all, err := s.exec(xid.GetNamesByOwnerMethod, true, s.caller, uint64(0), uint64(0))
	s.Require().NoError(err)
	s.Require().Equal([]string{"alice", "bbb", "ccc", "ddd"}, all[0])
	s.Require().Equal([]string{"epix", "epix", "epix", "epix"}, all[1])

	page, err := s.exec(xid.GetNamesByOwnerMethod, true, s.caller, uint64(1), uint64(2))
	s.Require().NoError(err)
	s.Require().Equal([]string{"bbb", "ccc"}, page[0])

	none, err := s.exec(xid.GetNamesByOwnerMethod, true, common.HexToAddress("0x9999999999999999999999999999999999999999"), uint64(0), uint64(10))
	s.Require().NoError(err)
	s.Require().Empty(none[0])
}

func (s *TxTestSuite) TestGetTLDAndParams() {
	s.keeper.SetTLDConfig(s.ctx, types.TLDConfig{
		Tld: "xyz", Enabled: false,
		PriceTiers: []types.PriceTier{{MaxLength: 3, Price: math.NewInt(1000)}, {MaxLength: 64, Price: math.NewInt(10)}},
	})
	out, err := s.exec(xid.GetTLDMethod, true, "XYZ")
	s.Require().NoError(err)
	s.Require().Equal(true, out[0])
	s.Require().Equal(false, out[1])
	s.Require().Equal([]uint32{3, 64}, out[2])
	s.Require().Equal([]*big.Int{big.NewInt(1000), big.NewInt(10)}, out[3])

	out, err = s.exec(xid.GetTLDMethod, true, "nope")
	s.Require().NoError(err)
	s.Require().Equal(false, out[0])
	s.Require().Empty(out[2])

	params := s.keeper.GetParams(s.ctx)
	out, err = s.exec(xid.GetParamsMethod, true)
	s.Require().NoError(err)
	s.Require().Equal([]interface{}{params.FeeDenom, params.MinNameLength, params.MaxNameLength}, out)
}

func (s *TxTestSuite) TestGetDNSRecords() {
	s.Require().NoError(s.call(xid.SetDNSRecordMethod, "alice", "epix", uint16(types.DNSRecordTypeA), "1.2.3.4", uint32(300)))
	s.Require().NoError(s.call(xid.SetDNSRecordMethod, "alice", "epix", uint16(types.DNSRecordTypeTXT), "hello", uint32(60)))

	out, err := s.exec(xid.GetDNSRecordsMethod, true, "ALICE", "epix")
	s.Require().NoError(err)
	s.Require().Equal([]uint16{uint16(types.DNSRecordTypeA), uint16(types.DNSRecordTypeTXT)}, out[0])
	s.Require().Equal([]string{"1.2.3.4", "hello"}, out[1])
	s.Require().Equal([]uint32{300, 60}, out[2])

	out, err = s.exec(xid.GetDNSRecordsMethod, true, "nobody", "epix")
	s.Require().NoError(err)
	s.Require().Empty(out[0])
}
