//go:build !v080_blocktime_fallback

package evmd

import (
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// acceptOldBlockTimeAtPendingUpgrade does nothing in the stock build. The
// fallback build (make build-v080-blocktime-fallback) replaces it, see
// upgrade_block_time_fallback.go.
func (app *EVMD) acceptOldBlockTimeAtPendingUpgrade(sdk.Context) {}
