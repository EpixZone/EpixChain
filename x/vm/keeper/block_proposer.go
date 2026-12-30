package keeper

import (
	"github.com/ethereum/go-ethereum/common"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	evmtrace "github.com/cosmos/evm/trace"

	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// GetCoinbaseAddress converts the block proposer's validator operator address to an Ethereum address
// for use as block.coinbase in the EVM.
func (k Keeper) GetCoinbaseAddress(ctx sdk.Context, proposerAddress sdk.ConsAddress) (_ common.Address, err error) {
	ctx, span := ctx.StartSpan(tracer, "GetCoinbaseAddress", trace.WithAttributes(
		attribute.String("proposer_address", proposerAddress.String()),
	))
	defer func() { evmtrace.EndSpanErr(span, err) }()
	proposerAddress = GetProposerAddress(ctx, proposerAddress)
	if len(proposerAddress) == 0 {
		// it's ok that proposer address don't exsits in some contexts like CheckTx.
		return common.Address{}, nil
	}
	validator, err := k.stakingKeeper.GetValidatorByConsAddr(ctx, proposerAddress)
	if err != nil {
		// A validator that rotates its consensus key signs with the new key
		// from the height where the staking module applies the rotation, and
		// the consensus address index only moves in the end blocker of that
		// height. A block proposed there under the new key is still a block
		// of that validator, so resolve it through the pending rotation.
		if operator, ok := k.pendingRotationOperator(ctx, proposerAddress); ok {
			return common.BytesToAddress(operator), nil
		}
		return common.Address{}, errorsmod.Wrapf(
			stakingtypes.ErrNoValidatorFound,
			"failed to retrieve validator from block proposer address %s. Error: %s",
			proposerAddress.String(),
			err.Error(),
		)
	}

	bz, err := k.stakingKeeper.ValidatorAddressCodec().StringToBytes(validator.GetOperator())
	if err != nil {
		return common.Address{}, errorsmod.Wrapf(
			err,
			"failed to convert validator operator address %s to bytes",
			validator.GetOperator(),
		)
	}
	return common.BytesToAddress(bz), nil
}

// pendingRotationOperator returns the operator of the validator that is
// rotating its consensus key to consAddr, if the rotation has not been applied
// to the consensus address index yet. An address a validator rotated away
// from never resolves here.
func (k Keeper) pendingRotationOperator(ctx sdk.Context, consAddr sdk.ConsAddress) (sdk.ValAddress, bool) {
	kind, operator, found, err := k.stakingKeeper.GetRotationLockedConsAddr(ctx, consAddr)
	if err != nil || !found || kind != stakingtypes.ConsAddrLockPendingTo || len(operator) == 0 {
		return nil, false
	}
	return operator, true
}

// GetProposerAddress returns current block proposer's address when provided proposer address is empty.
func GetProposerAddress(ctx sdk.Context, proposerAddress sdk.ConsAddress) sdk.ConsAddress {
	if len(proposerAddress) == 0 {
		proposerAddress = ctx.BlockHeader().ProposerAddress
	}
	return proposerAddress
}
