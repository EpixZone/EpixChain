package keeper

import (
	"context"

	"github.com/cosmos/evm/x/epixmint/types"

	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
)

var _ types.MsgServer = &Keeper{}

// UpdateParams implements the gRPC MsgServer interface. When an UpdateParams
// proposal passes, it updates the module parameters. The update can only be
// performed if the requested authority is the Cosmos SDK governance module
// account.
func (k Keeper) UpdateParams(goCtx context.Context, req *types.MsgUpdateParams) (*types.MsgUpdateParamsResponse, error) {
	if k.authority != req.Authority {
		return nil, errorsmod.Wrapf(govtypes.ErrInvalidSigner, "invalid authority; expected %s, got %s", k.authority, req.Authority)
	}

	ctx := sdk.UnwrapSDKContext(goCtx)

	// The mint denom is fixed at genesis. The supply cap and the supply
	// queries read the supply of this denom, so changing it would restart
	// emission from zero in a new coin.
	if current := k.GetParams(ctx); current.MintDenom != "" && req.Params.MintDenom != current.MintDenom {
		return nil, errorsmod.Wrapf(
			sdkerrors.ErrInvalidRequest,
			"mint_denom cannot be changed: have %s, got %s", current.MintDenom, req.Params.MintDenom,
		)
	}

	if err := k.SetParams(ctx, req.Params); err != nil {
		return nil, err
	}

	return &types.MsgUpdateParamsResponse{}, nil
}
