package xid_test

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/precompiles/xid"
	"github.com/cosmos/evm/x/vm/statedb"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	"github.com/cosmos/evm/x/vm/types/mocks"
	"github.com/cosmos/evm/x/xid/keeper"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
)

// A DELEGATECALL into the precompile runs it with a nil value. With empty
// calldata that used to panic out of the EVM and fail the whole transaction.
// It has to come back as a revert of the sub-call, like any other bad call.
func TestDelegateCallWithEmptyCalldataReverts(t *testing.T) {
	origin := common.HexToAddress("0x1111111111111111111111111111111111111111")
	caller := common.HexToAddress("0x2222222222222222222222222222222222222222")
	addr := common.HexToAddress(evmtypes.XIDPrecompileAddress)

	for name, input := range map[string][]byte{
		"nil calldata":         nil,
		"zero length calldata": {},
		"one byte":             {0x00},
		"unknown selector":     {0xde, 0xad, 0xbe, 0xef},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := testutil.DefaultContext(storetypes.NewKVStoreKey("test"), storetypes.NewTransientStoreKey("test_t"))
			stateDB := statedb.New(ctx, mocks.NewEVMKeeper(), statedb.NewEmptyTxConfig())
			evm := vm.NewEVM(vm.BlockContext{BlockNumber: big.NewInt(1), Time: 1}, stateDB, params.TestChainConfig, vm.Config{})

			// the keeper is not reached: the call fails while the method is looked up
			p := xid.NewPrecompile(keeper.Keeper{}, nil)
			evm.WithPrecompiles(map[common.Address]vm.PrecompiledContract{addr: p})

			var err error
			require.NotPanics(t, func() {
				_, _, err = evm.DelegateCall(origin, caller, addr, input, 50_000, uint256.NewInt(0))
			})
			require.ErrorIs(t, err, vm.ErrExecutionReverted)
		})
	}
}
