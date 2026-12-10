package erc20

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// A DELEGATECALL runs the precompile with a nil value. The check that refuses
// funds must read that as "no funds", not dereference it.
func TestExecuteWithNilValue(t *testing.T) {
	p := Precompile{ABI: ABI}
	caller := common.HexToAddress("0x1111111111111111111111111111111111111111")
	addr := common.HexToAddress("0x2222222222222222222222222222222222222222")

	for name, input := range map[string][]byte{
		"empty calldata":   nil,
		"one byte":         {0x00},
		"unknown selector": {0xde, 0xad, 0xbe, 0xef},
	} {
		t.Run(name, func(t *testing.T) {
			contract := vm.NewPrecompile(caller, addr, nil, 100_000)
			contract.Input = input

			var err error
			require.NotPanics(t, func() {
				_, err = p.Execute(sdk.Context{}, nil, contract, true)
			})
			// no method matches, so the call fails before any keeper is used
			require.Error(t, err)
			require.NotContains(t, err.Error(), "cannot receive funds")
		})
	}

	// a call that does carry funds is still refused
	contract := vm.NewPrecompile(caller, addr, uint256.NewInt(1), 100_000)
	_, err := p.Execute(sdk.Context{}, nil, contract, true)
	require.ErrorContains(t, err, "cannot receive funds")
}
