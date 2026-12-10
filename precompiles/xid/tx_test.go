package xid_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/suite"

	"github.com/cosmos/evm/precompiles/xid"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	xidmodule "github.com/cosmos/evm/x/xid"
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

// noopBank accepts every fee transfer and burn so Register can run without a
// real bank module.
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

// logStateDB records EVM logs; no other StateDB method is used by the xID
// precompile's write methods.
type logStateDB struct {
	vm.StateDB
	logs []*ethtypes.Log
}

func (s *logStateDB) AddLog(l *ethtypes.Log) { s.logs = append(s.logs, l) }

type TxTestSuite struct {
	suite.Suite

	ctx     sdk.Context
	keeper  keeper.Keeper
	p       *xid.Precompile
	stateDB *logStateDB
	caller  common.Address
	owner   sdk.AccAddress
}

func TestTxTestSuite(t *testing.T) {
	suite.Run(t, new(TxTestSuite))
}

func (s *TxTestSuite) SetupTest() {
	encCfg := moduletestutil.MakeTestEncodingConfig()
	key := storetypes.NewKVStoreKey(types.StoreKey)
	testCtx := testutil.DefaultContextWithDB(s.T(), key, storetypes.NewTransientStoreKey("transient_test"))
	s.ctx = testCtx.Ctx.WithBlockHeight(1)
	s.keeper = keeper.NewKeeper(encCfg.Codec, key, authtypes.NewModuleAddress("gov").String(), noopBank{}, nil, nil)
	s.p = xid.NewPrecompile(s.keeper, nil)
	s.stateDB = &logStateDB{}
	s.caller = common.HexToAddress("0x1111111111111111111111111111111111111111")
	s.owner = sdk.AccAddress(s.caller.Bytes())

	s.keeper.SetTLDConfig(s.ctx, types.TLDConfig{
		Tld:        "epix",
		Enabled:    true,
		PriceTiers: []types.PriceTier{{MaxLength: 64, Price: math.NewInt(1)}},
	})
	// "alice.epix" is registered through the precompile with a mixed-case name,
	// which RegisterNameRecord stores as "alice".
	err := s.call(xid.RegisterMethod, "Alice", "EPIX")
	s.Require().NoError(err)
	_, found := s.keeper.GetNameRecord(s.ctx, "epix", "alice")
	s.Require().True(found, "register must store the lowercase name")
}

func (s *TxTestSuite) contract() *vm.Contract {
	return vm.NewContract(s.caller, common.HexToAddress(evmtypes.XIDPrecompileAddress), uint256.NewInt(0), 10_000_000, nil)
}

// withProofs completes the arguments of the two writes that need a step
// before them, so tests can call them with the arguments they had before
// v0.7.6: register(name, tld) commits first (one block back) and gets the
// secret, and linkIdentity(..., rlnCommitment) gets the identity's link
// proof (an empty signature for an address that is not a test identity).
func (s *TxTestSuite) withProofs(methodName string, args []interface{}) []interface{} {
	switch {
	case methodName == xid.RegisterMethod && len(args) == 2:
		name, _ := args[0].(string)
		tld, _ := args[1].(string)
		owner := sdk.AccAddress(s.caller.Bytes()).String()
		msg := xidtestutil.CommitForTest(s.ctx, s.keeper, &types.MsgRegisterName{Owner: owner, Name: name, Tld: tld})
		var secret [32]byte
		copy(secret[:], msg.Secret)
		return append(args, secret)
	case methodName == xid.LinkIdentityMethod && len(args) == 5:
		name, _ := args[0].(string)
		tld, _ := args[1].(string)
		address, _ := args[2].(string)
		msg := xidtestutil.SignLinkForTest(s.ctx.ChainID(), &types.MsgLinkIdentity{
			Owner: sdk.AccAddress(s.caller.Bytes()).String(), Name: name, Tld: tld, Identity: types.LinkedIdentity{Address: address},
		})
		return append(args, append([]byte{}, msg.IdentitySignature...))
	}
	return args
}

// call runs a precompile write method as s.caller.
func (s *TxTestSuite) call(methodName string, args ...interface{}) error {
	method := s.p.Methods[methodName]
	contract := s.contract()
	args = s.withProofs(methodName, args)
	switch methodName {
	case xid.RegisterMethod:
		_, err := s.p.Register(s.ctx, contract, s.stateDB, &method, args)
		return err
	case xid.TransferNameMethod:
		_, err := s.p.TransferName(s.ctx, contract, s.stateDB, &method, args)
		return err
	case xid.UpdateProfileMethod:
		_, err := s.p.UpdateProfile(s.ctx, contract, s.stateDB, &method, args)
		return err
	case xid.SetDNSRecordMethod:
		_, err := s.p.SetDNSRecord(s.ctx, contract, s.stateDB, &method, args)
		return err
	case xid.DeleteDNSRecordMethod:
		_, err := s.p.DeleteDNSRecord(s.ctx, contract, s.stateDB, &method, args)
		return err
	case xid.LinkIdentityMethod:
		_, err := s.p.LinkIdentity(s.ctx, contract, s.stateDB, &method, args)
		return err
	case xid.UnlinkIdentityMethod:
		_, err := s.p.UnlinkIdentity(s.ctx, contract, s.stateDB, &method, args)
		return err
	case xid.RemoveIdentityMethod:
		_, err := s.p.RemoveIdentity(s.ctx, contract, s.stateDB, &method, args)
		return err
	case xid.AttestStateDigestMethod:
		_, err := s.p.AttestStateDigest(s.ctx, contract, s.stateDB, &method, args)
		return err
	case xid.SetPrimaryNameMethod:
		_, err := s.p.SetPrimaryName(s.ctx, contract, s.stateDB, &method, args)
		return err
	}
	s.FailNow("unknown method " + methodName)
	return nil
}

// --- Validation parity with the Cosmos Msg ValidateBasic -------------------

func (s *TxTestSuite) TestUpdateProfile_RejectsOversizeFields() {
	err := s.call(xid.UpdateProfileMethod, "alice", "epix", strings.Repeat("a", types.MaxAvatarLength+1), "bio")
	s.Require().ErrorIs(err, types.ErrInvalidProfile)

	err = s.call(xid.UpdateProfileMethod, "alice", "epix", "avatar", strings.Repeat("b", types.MaxBioLength+1))
	s.Require().ErrorIs(err, types.ErrInvalidProfile)

	_, found := s.keeper.GetProfileRecord(s.ctx, "epix", "alice")
	s.Require().False(found, "a rejected profile must not be stored")

	// At the limits it is accepted.
	err = s.call(xid.UpdateProfileMethod, "alice", "epix", strings.Repeat("a", types.MaxAvatarLength), strings.Repeat("b", types.MaxBioLength))
	s.Require().NoError(err)
}

func (s *TxTestSuite) TestSetDNSRecord_RejectsInvalidRecords() {
	cases := []struct {
		name       string
		recordType uint16
		value      string
		ttl        uint32
	}{
		{"unsupported type", 99, "1.2.3.4", 300},
		{"type zero", 0, "1.2.3.4", 300},
		{"empty value", uint16(types.DNSRecordTypeA), "", 300},
		{"oversize value", uint16(types.DNSRecordTypeTXT), strings.Repeat("x", types.MaxDNSValueLength+1), 300},
		{"ttl below minimum", uint16(types.DNSRecordTypeA), "1.2.3.4", types.MinDNSTTL - 1},
		{"ttl above maximum", uint16(types.DNSRecordTypeA), "1.2.3.4", types.MaxDNSTTL + 1},
	}
	for _, tc := range cases {
		err := s.call(xid.SetDNSRecordMethod, "alice", "epix", tc.recordType, tc.value, tc.ttl)
		s.Require().ErrorIs(err, types.ErrInvalidDNSRecord, tc.name)
	}
	s.Require().Empty(s.keeper.GetAllDNSRecords(s.ctx, "epix", "alice"), "rejected records must not be stored")

	err := s.call(xid.SetDNSRecordMethod, "alice", "epix", uint16(types.DNSRecordTypeA), "1.2.3.4", uint32(0))
	s.Require().NoError(err)
	s.Require().Len(s.keeper.GetAllDNSRecords(s.ctx, "epix", "alice"), 1)
}

func (s *TxTestSuite) TestDeleteDNSRecord_RequiresExistingRecord() {
	setupLogs := len(s.stateDB.logs)
	err := s.call(xid.DeleteDNSRecordMethod, "alice", "epix", uint16(types.DNSRecordTypeA))
	s.Require().ErrorContains(err, "not found")
	s.Require().Len(s.stateDB.logs, setupLogs, "no DNSRecordDeleted log for a missing record")

	// Type 0 is not refused as such: there is just no such record.
	err = s.call(xid.DeleteDNSRecordMethod, "alice", "epix", uint16(0))
	s.Require().ErrorContains(err, "record type 0 not found")
	s.Require().Len(s.stateDB.logs, setupLogs)
}

// The precompile of v0.7.5 stored a DNS record of type 0 and an identity
// with an empty address without a check. The owner must still be able to
// delete, unlink and remove such records.
func (s *TxTestSuite) TestRecordsOfTheOldPrecompile_CanBeRemoved() {
	// Write the records the way v0.7.5 stored them. The import path does not
	// validate the identity fields.
	s.keeper.SetDNSRecordEntry(s.ctx, "epix", "alice", types.DNSRecord{RecordType: 0, Value: "x"})
	s.Require().NoError(s.keeper.ImportLinkedIdentityEntry(s.ctx, "epix", "alice", types.LinkedIdentity{Address: "", Active: true}))
	s.keeper.UpdateDomainInTree(s.ctx, "epix", "alice")
	s.Require().Len(s.keeper.GetAllDNSRecords(s.ctx, "epix", "alice"), 1)
	s.Require().Equal(1, s.keeper.CountLinkedIdentities(s.ctx, "epix", "alice"))

	s.Require().NoError(s.call(xid.DeleteDNSRecordMethod, "alice", "epix", uint16(0)))
	s.Require().Empty(s.keeper.GetAllDNSRecords(s.ctx, "epix", "alice"))

	s.Require().NoError(s.call(xid.UnlinkIdentityMethod, "alice", "epix", ""))
	identity, found := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", "")
	s.Require().True(found)
	s.Require().False(identity.Active)

	s.Require().NoError(s.call(xid.RemoveIdentityMethod, "alice", "epix", ""))
	s.Require().Zero(s.keeper.CountLinkedIdentities(s.ctx, "epix", "alice"))
	s.requireProofFolds("alice")

	// Linking an empty address is still refused.
	err := s.call(xid.LinkIdentityMethod, "alice", "epix", "", "label", "")
	s.Require().ErrorIs(err, types.ErrInvalidIdentity)

	// The state without the records exports as a valid genesis.
	s.Require().NoError(xidmodule.ExportGenesis(s.ctx, s.keeper).Validate())
}

func (s *TxTestSuite) TestTransferName_RejectsZeroAddressAndSelf() {
	err := s.call(xid.TransferNameMethod, "alice", "epix", common.Address{})
	s.Require().ErrorContains(err, "zero address")

	err = s.call(xid.TransferNameMethod, "alice", "epix", s.caller)
	s.Require().ErrorContains(err, "yourself")

	record, _ := s.keeper.GetNameRecord(s.ctx, "epix", "alice")
	s.Require().Equal(s.owner.String(), record.Owner)
}

func (s *TxTestSuite) TestLinkIdentity_RejectsEmptyAddress() {
	err := s.call(xid.LinkIdentityMethod, "alice", "epix", "", "label", "")
	s.Require().ErrorIs(err, types.ErrInvalidIdentity)
	s.Require().Empty(s.keeper.GetAllLinkedIdentities(s.ctx, "epix", "alice"))
}

// EVM calldata can carry any bytes in a string argument. A string that is not
// valid UTF-8 would be rewritten when the record is stored as JSON, so the
// write methods refuse it, as the Cosmos messages do.
func (s *TxTestSuite) TestWriteMethods_RejectInvalidUTF8() {
	setupLogs := len(s.stateDB.logs)
	err := s.call(xid.LinkIdentityMethod, "alice", "epix", "epix1x\xff", "label", "")
	s.Require().ErrorIs(err, types.ErrInvalidIdentity)
	err = s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("x"), "l\xffabel", "")
	s.Require().ErrorIs(err, types.ErrInvalidIdentity)
	s.Require().Empty(s.keeper.GetAllLinkedIdentities(s.ctx, "epix", "alice"))

	err = s.call(xid.UpdateProfileMethod, "alice", "epix", "avatar", "bio\xff")
	s.Require().ErrorIs(err, types.ErrInvalidProfile)
	err = s.call(xid.UpdateProfileMethod, "alice", "epix", "avatar\xff", "bio")
	s.Require().ErrorIs(err, types.ErrInvalidProfile)
	_, found := s.keeper.GetProfileRecord(s.ctx, "epix", "alice")
	s.Require().False(found)

	err = s.call(xid.SetDNSRecordMethod, "alice", "epix", uint16(types.DNSRecordTypeTXT), "v=\xff", uint32(300))
	s.Require().ErrorIs(err, types.ErrInvalidDNSRecord)
	s.Require().Empty(s.keeper.GetAllDNSRecords(s.ctx, "epix", "alice"))

	s.Require().Len(s.stateDB.logs, setupLogs, "only the logs from the setup")
}

func (s *TxTestSuite) TestLinkIdentity_SetsTheRlnCommitment() {
	commitment := strings.Repeat("0", 63) + "7"
	err := s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("identity"), "label", strings.Repeat("f", 64))
	s.Require().ErrorIs(err, types.ErrInvalidRlnCommitment, "above the field modulus")
	s.Require().Empty(s.keeper.GetAllLinkedIdentities(s.ctx, "epix", "alice"))

	s.Require().NoError(s.call(xid.LinkIdentityMethod, "Alice", "EPIX", xidtestutil.TestIdentityAddress("identity"), "label", commitment))
	identity, _ := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", xidtestutil.TestIdentityAddress("identity"))
	s.Require().Equal(commitment, identity.RlnCommitment)
	res, err := s.keeper.RlnRoster(s.ctx, &types.QueryRlnRosterRequest{})
	s.Require().NoError(err)
	s.Require().Len(res.Entries, 1)
	s.Require().Equal(xidtestutil.TestIdentityAddress("identity"), res.Entries[0].Address)

	err = s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("other"), "label", commitment)
	s.Require().ErrorIs(err, types.ErrRlnCommitmentTaken, "a commitment belongs to one identity")

	// Linking the same address again replaces the commitment; "" clears it.
	s.Require().NoError(s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("identity"), "label", ""))
	res, err = s.keeper.RlnRoster(s.ctx, &types.QueryRlnRosterRequest{})
	s.Require().NoError(err)
	s.Require().Empty(res.Entries)
}

func (s *TxTestSuite) TestLinkIdentity_OnlyTheOwner() {
	s.caller = common.HexToAddress("0x2222222222222222222222222222222222222222")
	err := s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("identity"), "label", strings.Repeat("0", 63)+"7")
	s.Require().ErrorContains(err, "caller is not the owner")
	res, err := s.keeper.RlnRoster(s.ctx, &types.QueryRlnRosterRequest{})
	s.Require().NoError(err)
	s.Require().Empty(res.Entries)
}

func (s *TxTestSuite) TestUnlinkIdentity_RejectsAlreadyUnlinked() {
	err := s.call(xid.LinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("identity"), "label", "")
	s.Require().NoError(err)
	err = s.call(xid.UnlinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("identity"))
	s.Require().NoError(err)
	first, _ := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", xidtestutil.TestIdentityAddress("identity"))

	s.ctx = s.ctx.WithBlockHeight(s.ctx.BlockHeight() + 10)
	err = s.call(xid.UnlinkIdentityMethod, "alice", "epix", xidtestutil.TestIdentityAddress("identity"))
	s.Require().ErrorContains(err, "already unlinked")

	again, _ := s.keeper.GetLinkedIdentityEntry(s.ctx, "epix", "alice", xidtestutil.TestIdentityAddress("identity"))
	s.Require().Equal(first.RevokedAt, again.RevokedAt, "a second unlink must not rewrite RevokedAt")

	// An empty address is not refused as such: there is just no such record.
	err = s.call(xid.UnlinkIdentityMethod, "alice", "epix", "")
	s.Require().ErrorContains(err, "not found")
}

func (s *TxTestSuite) TestAttestStateDigest_RejectsMalformedInput() {
	err := s.call(xid.AttestStateDigestMethod, strings.Repeat("ab", 32), "")
	s.Require().ErrorIs(err, types.ErrInvalidAttestation)

	err = s.call(xid.AttestStateDigestMethod, "not-hex", "sig")
	s.Require().ErrorIs(err, types.ErrInvalidAttestation)
}

func (s *TxTestSuite) TestRegister_RejectsInvalidName() {
	err := s.call(xid.RegisterMethod, "-bad-", "epix")
	s.Require().ErrorIs(err, types.ErrInvalidName)
}

// --- Name case normalization ----------------------------------------------

func (s *TxTestSuite) TestWriteMethods_NormalizeNameCase() {
	err := s.call(xid.UpdateProfileMethod, "Alice", "EPIX", "avatar", "bio")
	s.Require().NoError(err)
	profile, found := s.keeper.GetProfileRecord(s.ctx, "epix", "alice")
	s.Require().True(found)
	s.Require().Equal("bio", profile.Bio)

	err = s.call(xid.SetDNSRecordMethod, "ALICE", "Epix", uint16(types.DNSRecordTypeA), "1.2.3.4", uint32(300))
	s.Require().NoError(err)
	_, found = s.keeper.GetDNSRecordEntry(s.ctx, "epix", "alice", types.DNSRecordTypeA)
	s.Require().True(found)

	err = s.call(xid.DeleteDNSRecordMethod, "aLiCe", "epix", uint16(types.DNSRecordTypeA))
	s.Require().NoError(err)
	_, found = s.keeper.GetDNSRecordEntry(s.ctx, "epix", "alice", types.DNSRecordTypeA)
	s.Require().False(found)

	err = s.call(xid.LinkIdentityMethod, "Alice", "epix", xidtestutil.TestIdentityAddress("identity"), "label", "")
	s.Require().NoError(err)
	err = s.call(xid.UnlinkIdentityMethod, "Alice", "epix", xidtestutil.TestIdentityAddress("identity"))
	s.Require().NoError(err)

	err = s.call(xid.SetPrimaryNameMethod, "Alice", "EPIX")
	s.Require().NoError(err)
	tld, name, found := s.keeper.GetPrimaryNameEntry(s.ctx, s.owner)
	s.Require().True(found)
	s.Require().Equal("epix", tld)
	s.Require().Equal("alice", name)

	newOwner := common.HexToAddress("0x2222222222222222222222222222222222222222")
	err = s.call(xid.TransferNameMethod, "Alice", "EPIX", newOwner)
	s.Require().NoError(err)
	record, _ := s.keeper.GetNameRecord(s.ctx, "epix", "alice")
	s.Require().Equal(sdk.AccAddress(newOwner.Bytes()).String(), record.Owner)
}

func (s *TxTestSuite) TestQueries_NormalizeNameCase() {
	method := s.p.Methods[xid.ResolveMethod]
	bz, err := s.p.Resolve(s.ctx, &method, []interface{}{"Alice", "EPIX"})
	s.Require().NoError(err)
	out, err := method.Outputs.Unpack(bz)
	s.Require().NoError(err)
	s.Require().Equal(s.caller, out[0].(common.Address))
}

// reverseResolve of an address without a primary name returns the first name
// in its owner index and reads only that one, so the gas a calling contract
// pays does not grow with the number of names the address holds.
func (s *TxTestSuite) TestReverseResolve_FallbackGasDoesNotGrowWithNameCount() {
	reverse := func() (string, uint64) {
		method := s.p.Methods[xid.ReverseResolveMethod]
		ctx := s.ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
		bz, err := s.p.ReverseResolve(ctx, &method, []interface{}{s.caller})
		s.Require().NoError(err)
		out, err := method.Outputs.Unpack(bz)
		s.Require().NoError(err)
		s.Require().Equal("epix", out[1].(string))

		bech32Method := s.p.Methods[xid.ReverseResolveBech32Method]
		bz, err = s.p.ReverseResolveBech32(s.ctx, &bech32Method, []interface{}{s.owner.String()})
		s.Require().NoError(err)
		bech32Out, err := bech32Method.Outputs.Unpack(bz)
		s.Require().NoError(err)
		s.Require().Equal(out[0], bech32Out[0])
		return out[0].(string), ctx.GasMeter().GasConsumed()
	}

	// alice.epix is the primary name from the setup. Without a primary name
	// the first name of the index is returned.
	s.keeper.DeletePrimaryNameEntry(s.ctx, s.owner)
	name, few := reverse()
	s.Require().Equal("alice", name)

	for i := 0; i < 40; i++ {
		s.Require().NoError(s.call(xid.RegisterMethod, fmt.Sprintf("more%03d", i), "epix"))
	}
	// The first of these registrations became the primary name.
	s.keeper.DeletePrimaryNameEntry(s.ctx, s.owner)
	name, many := reverse()
	s.Require().Equal("alice", name)
	s.Require().Equal(few, many)
}

// reverseResolveBech32 takes any bech32 address. The owner index is keyed by
// 20 bytes of the owner, so an address of another length used to resolve to
// the name of the 20-byte account that shares those bytes.
func (s *TxTestSuite) TestReverseResolveBech32_OnlyTheExactOwner() {
	resolve := func(address string) (string, string) {
		method := s.p.Methods[xid.ReverseResolveBech32Method]
		bz, err := s.p.ReverseResolveBech32(s.ctx, &method, []interface{}{address})
		s.Require().NoError(err)
		out, err := method.Outputs.Unpack(bz)
		s.Require().NoError(err)
		return out[0].(string), out[1].(string)
	}

	// s.owner (20 bytes) owns alice.epix.
	name, tld := resolve(s.owner.String())
	s.Require().Equal("alice", name)
	s.Require().Equal("epix", tld)

	// A 32-byte address that starts with the owner's bytes owns nothing.
	long := sdk.AccAddress(append(append([]byte{}, s.owner.Bytes()...), []byte("twelve_bytes")...))
	name, tld = resolve(long.String())
	s.Require().Empty(name)
	s.Require().Empty(tld)

	// A 12-byte address is padded with zeros to a 20-byte account that owns
	// a name.
	s.caller = common.HexToAddress("0x0000000000000000aabbccddeeff00112233aabb")
	s.Require().NoError(s.call(xid.RegisterMethod, "padded", "epix"))
	name, _ = resolve(sdk.AccAddress(s.caller.Bytes()).String())
	s.Require().Equal("padded", name)
	name, tld = resolve(sdk.AccAddress(s.caller.Bytes()[8:]).String())
	s.Require().Empty(name)
	s.Require().Empty(tld)

	// The primary name of the owner is untouched by the lookups above.
	_, primary, found := s.keeper.GetPrimaryNameEntry(s.ctx, s.owner)
	s.Require().True(found)
	s.Require().Equal("alice", primary)
}

func (s *TxTestSuite) TestRegister_EmitsNormalizedName() {
	// SetupTest registered "Alice"."EPIX"; the NameRegistered log must carry
	// the stored (lowercase) name and TLD.
	s.Require().NotEmpty(s.stateDB.logs)
	event := s.p.Events[xid.EventNameRegistered]
	vals, err := event.Inputs.NonIndexed().Unpack(s.stateDB.logs[0].Data)
	s.Require().NoError(err)
	s.Require().Equal("alice", vals[0])
	s.Require().Equal("epix", vals[1])
}

// Precompile writes update only the written name's leaf, so their gas does not
// grow with the number of registered names, and every name keeps a proof that
// folds up to the stored state digest.
func (s *TxTestSuite) TestRegisterGasDoesNotGrowWithNameCount() {
	gasFor := func(name string) uint64 {
		base := s.ctx
		s.ctx = base.WithGasMeter(storetypes.NewInfiniteGasMeter())
		s.Require().NoError(s.call(xid.RegisterMethod, name, "epix"))
		used := s.ctx.GasMeter().GasConsumed()
		s.ctx = base
		return used
	}

	early := gasFor("early")
	for i := 0; i < 600; i++ {
		s.Require().NoError(s.call(xid.RegisterMethod, fmt.Sprintf("bulk%04d", i), "epix"))
	}
	late := gasFor("late")
	s.Require().Less(late, early*2, "register gas grew with the name count: early %d, late %d", early, late)

	digest, found := s.keeper.GetStateDigest(s.ctx)
	s.Require().True(found)
	s.Require().EqualValues(603, digest.NumNames)
	for _, name := range []string{"alice", "early", "bulk0000", "bulk0300", "bulk0599", "late"} {
		proof, err := s.keeper.GenerateProof(s.ctx, "epix", name)
		s.Require().NoError(err)
		node, err := hex.DecodeString(proof.LeafHash)
		s.Require().NoError(err)
		idx := proof.LeafIndex
		for _, siblingHex := range proof.Siblings {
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
}
