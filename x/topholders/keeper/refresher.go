package keeper

import (
	"context"
	"fmt"
	"time"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// QueryContextFn returns a read-only context over the latest COMMITTED state,
// such as baseapp's CreateQueryContext(0, false).
type QueryContextFn func() (sdk.Context, error)

// RunRefresher rebuilds the top holders cache from committed state, first
// straight away and then every interval, until ctx is cancelled. When a
// refresh fails (for example before the node has committed its first block)
// it tries again after retry instead.
//
// The cache is node-local, so it must never be built inside block execution:
// a node that enables topholders has to compute exactly the same state as one
// that does not. Run this on its own goroutine.
func (k *Keeper) RunRefresher(ctx context.Context, interval, retry time.Duration, newCtx QueryContextFn) {
	wait := time.Duration(0)
	for {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		wait = interval
		qctx, err := newCtx()
		if err != nil {
			// Expected until the node has committed a block after start.
			k.logger.Debug("top holders cache: committed state not ready, will retry", "error", err, "retry_in", retry)
			wait = retry
			continue
		}
		if err := k.safeUpdateCache(qctx); err != nil {
			k.logger.Error("top holders cache refresh failed, will retry", "error", err, "retry_in", retry)
			wait = retry
		}
	}
}

// safeUpdateCache runs one cache rebuild, turning a panic in the scan (e.g.
// the queried version being pruned mid-iteration) into an error: this runs on
// a background goroutine, where an unrecovered panic would take the whole node
// down.
func (k *Keeper) safeUpdateCache(ctx sdk.Context) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic while rebuilding top holders cache: %v", r)
		}
	}()
	return k.UpdateCache(ctx)
}
