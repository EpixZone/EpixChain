package keeper

import storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"

// StoreKeyForTest returns the module's store key.
func (k Keeper) StoreKeyForTest() storetypes.StoreKey {
	return k.storeKey
}
