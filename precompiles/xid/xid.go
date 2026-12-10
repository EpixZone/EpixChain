package xid

import (
	"bytes"
	"fmt"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"

	_ "embed"

	cmn "github.com/cosmos/evm/precompiles/common"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	"github.com/cosmos/evm/x/xid/keeper"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// Method names matching the ABI
const (
	// Transactions
	RegisterMethod        = "register"
	TransferNameMethod    = "transferName"
	UpdateProfileMethod   = "updateProfile"
	SetDNSRecordMethod    = "setDNSRecord"
	DeleteDNSRecordMethod = "deleteDNSRecord"

	LinkIdentityMethod   = "linkIdentity"
	UnlinkIdentityMethod = "unlinkIdentity"
	RemoveIdentityMethod = "removeIdentity"

	SetPrimaryNameMethod = "setPrimaryName"

	CommitNameMethod       = "commitName"
	SetRlnCommitmentMethod = "setRlnCommitment"

	// Queries
	ResolveMethod                  = "resolve"
	ReverseResolveMethod           = "reverseResolve"
	GetProfileMethod               = "getProfile"
	GetDNSRecordMethod             = "getDNSRecord"
	GetRegistrationFeeMethod       = "getRegistrationFee"
	GetLinkedIdentitiesMethod      = "getLinkedIdentities"
	GetContentRootMethod           = "getContentRoot"
	ReverseResolveBech32Method     = "reverseResolveBech32"
	GetStateDigestMethod           = "getStateDigest"
	GetAttestationsMethod          = "getAttestations"
	AttestStateDigestMethod        = "attestStateDigest"
	GetPrimaryNameMethod           = "getPrimaryName"
	ReverseResolveByIdentityMethod = "reverseResolveByIdentity"
	GetNameCommitMethod            = "getNameCommit"
	GetNamesByOwnerMethod          = "getNamesByOwner"
	GetTLDMethod                   = "getTLD"
	GetParamsMethod                = "getParams"
	GetDNSRecordsMethod            = "getDNSRecords"
)

var _ vm.PrecompiledContract = &Precompile{}

var (
	//go:embed abi.json
	f   []byte
	ABI abi.ABI
)

func init() {
	var err error
	ABI, err = abi.JSON(bytes.NewReader(f))
	if err != nil {
		panic(err)
	}
}

// Precompile defines the xID precompile for EVM access
type Precompile struct {
	cmn.Precompile

	abi.ABI
	xidKeeper  keeper.Keeper
	bankKeeper cmn.BankKeeper
}

// NewPrecompile creates a new xID Precompile instance
func NewPrecompile(
	xidKeeper keeper.Keeper,
	bankKeeper cmn.BankKeeper,
) *Precompile {
	return &Precompile{
		Precompile: cmn.Precompile{
			KvGasConfig:           storetypes.KVGasConfig(),
			TransientKVGasConfig:  storetypes.TransientGasConfig(),
			ContractAddress:       common.HexToAddress(evmtypes.XIDPrecompileAddress),
			BalanceHandlerFactory: cmn.NewBalanceHandlerFactory(bankKeeper),
		},
		ABI:        ABI,
		xidKeeper:  xidKeeper,
		bankKeeper: bankKeeper,
	}
}

// RequiredGas returns the required bare minimum gas to execute the precompile.
func (p Precompile) RequiredGas(input []byte) uint64 {
	if len(input) < 4 {
		return 0
	}

	methodID := input[:4]
	method, err := p.MethodById(methodID)
	if err != nil {
		return 0
	}

	return p.Precompile.RequiredGas(input, p.IsTransaction(method))
}

// Name returns the name of the precompile, used by go-ethereum's PrecompiledContract interface.
func (Precompile) Name() string {
	return "xid"
}

// Run executes the precompile
func (p Precompile) Run(evm *vm.EVM, contract *vm.Contract, readonly bool) ([]byte, error) {
	return p.RunNativeAction(evm, contract, func(ctx sdk.Context) ([]byte, error) {
		return p.Execute(ctx, evm.StateDB, contract, readonly)
	})
}

// Execute dispatches to the appropriate method handler
func (p Precompile) Execute(ctx sdk.Context, stateDB vm.StateDB, contract *vm.Contract, readOnly bool) ([]byte, error) {
	method, args, err := cmn.SetupABI(p.ABI, contract, readOnly, p.IsTransaction)
	if err != nil {
		return nil, err
	}

	var bz []byte

	switch method.Name {
	// Transactions
	case RegisterMethod:
		bz, err = p.Register(ctx, contract, stateDB, method, args)
	case TransferNameMethod:
		bz, err = p.TransferName(ctx, contract, stateDB, method, args)
	case UpdateProfileMethod:
		bz, err = p.UpdateProfile(ctx, contract, stateDB, method, args)
	case SetDNSRecordMethod:
		bz, err = p.SetDNSRecord(ctx, contract, stateDB, method, args)
	case DeleteDNSRecordMethod:
		bz, err = p.DeleteDNSRecord(ctx, contract, stateDB, method, args)
	case LinkIdentityMethod:
		bz, err = p.LinkIdentity(ctx, contract, stateDB, method, args)
	case UnlinkIdentityMethod:
		bz, err = p.UnlinkIdentity(ctx, contract, stateDB, method, args)
	case RemoveIdentityMethod:
		bz, err = p.RemoveIdentity(ctx, contract, stateDB, method, args)
	case AttestStateDigestMethod:
		bz, err = p.AttestStateDigest(ctx, contract, stateDB, method, args)
	case SetPrimaryNameMethod:
		bz, err = p.SetPrimaryName(ctx, contract, stateDB, method, args)
	case CommitNameMethod:
		bz, err = p.CommitName(ctx, contract, stateDB, method, args)
	case SetRlnCommitmentMethod:
		bz, err = p.SetRlnCommitment(ctx, contract, stateDB, method, args)

	// Queries
	case ResolveMethod:
		bz, err = p.Resolve(ctx, method, args)
	case ReverseResolveMethod:
		bz, err = p.ReverseResolve(ctx, method, args)
	case GetProfileMethod:
		bz, err = p.GetProfile(ctx, method, args)
	case GetDNSRecordMethod:
		bz, err = p.GetDNSRecord(ctx, method, args)
	case GetRegistrationFeeMethod:
		bz, err = p.GetRegistrationFee(ctx, method, args)
	case GetLinkedIdentitiesMethod:
		bz, err = p.GetLinkedIdentities(ctx, method, args)
	case GetContentRootMethod:
		bz, err = p.GetContentRoot(ctx, method, args)
	case ReverseResolveBech32Method:
		bz, err = p.ReverseResolveBech32(ctx, method, args)
	case GetStateDigestMethod:
		bz, err = p.GetStateDigest(ctx, method, args)
	case GetAttestationsMethod:
		bz, err = p.GetAttestations(ctx, method, args)
	case GetPrimaryNameMethod:
		bz, err = p.GetPrimaryName(ctx, method, args)
	case ReverseResolveByIdentityMethod:
		bz, err = p.ReverseResolveByIdentity(ctx, method, args)
	case GetNameCommitMethod:
		bz, err = p.GetNameCommit(ctx, method, args)
	case GetNamesByOwnerMethod:
		bz, err = p.GetNamesByOwner(ctx, method, args)
	case GetTLDMethod:
		bz, err = p.GetTLD(ctx, method, args)
	case GetParamsMethod:
		bz, err = p.GetParams(ctx, method, args)
	case GetDNSRecordsMethod:
		bz, err = p.GetDNSRecords(ctx, method, args)
	default:
		return nil, fmt.Errorf(cmn.ErrUnknownMethod, method.Name)
	}

	return bz, err
}

// IsTransaction checks if the given method is a state-changing transaction
func (Precompile) IsTransaction(method *abi.Method) bool {
	switch method.Name {
	case RegisterMethod, TransferNameMethod, UpdateProfileMethod, SetDNSRecordMethod, DeleteDNSRecordMethod, LinkIdentityMethod, UnlinkIdentityMethod, RemoveIdentityMethod, AttestStateDigestMethod, SetPrimaryNameMethod,
		CommitNameMethod, SetRlnCommitmentMethod:
		return true
	default:
		return false
	}
}
