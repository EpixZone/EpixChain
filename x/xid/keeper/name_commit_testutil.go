//go:build test

package keeper

import (
	"crypto/sha256"

	"github.com/cosmos/evm/x/xid/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// CommitForTest stores the commitment msg reveals as if it was sent one block
// before ctx, fills in msg.Secret and returns msg. An owner that does not
// parse gets a secret and no commitment, so the Msg server reports the
// owner's error. ctx must be at height 1 or more.
func (k Keeper) CommitForTest(ctx sdk.Context, msg *types.MsgRegisterName) *types.MsgRegisterName {
	name, tld := types.NormalizeName(msg.Name), types.NormalizeTLD(msg.Tld)
	secret := sha256.Sum256([]byte("xid test secret/" + msg.Owner + "/" + name + "." + tld))
	msg.Secret = secret[:]

	owner, err := sdk.AccAddressFromBech32(msg.Owner)
	if err != nil {
		return msg
	}
	height := ctx.BlockHeight()
	if height < 1 {
		panic("CommitForTest needs a context at block height 1 or more")
	}
	commitment := types.ComputeNameCommitment(name, tld, owner.Bytes(), msg.Secret)
	if _, found := k.GetNameCommit(ctx, owner, commitment); found {
		return msg
	}
	commitCtx := ctx.WithBlockHeight(height - 1).WithEventManager(sdk.NewEventManager())
	if err := k.StoreNameCommit(commitCtx, owner, commitment); err != nil {
		// An owner that cannot own a name (not 20 bytes): leave it to the
		// Msg server to refuse.
		return msg
	}
	return msg
}

// StoreKeyForTest returns the module's store key.
func (k Keeper) StoreKeyForTest() storetypes.StoreKey {
	return k.storeKey
}
