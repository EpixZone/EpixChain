package evmd

import (
	"context"
	"time"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

const (
	// topHoldersRefreshInterval is how often the node-local top holders cache
	// is rebuilt from committed state.
	topHoldersRefreshInterval = time.Minute
	// topHoldersRetryInterval is how soon a failed rebuild is retried, e.g.
	// right after start, before the node has committed a block.
	topHoldersRetryInterval = 10 * time.Second
)

// startTopHoldersRefresher rebuilds the TopHolders cache on a background
// goroutine from the latest COMMITTED state, never inside block execution, so
// enabling topholders cannot change what this node computes for consensus.
func (app *EVMD) startTopHoldersRefresher() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	app.topHoldersStop = cancel
	app.topHoldersDone = done

	go func() {
		defer close(done)
		app.TopHoldersKeeper.RunRefresher(ctx, topHoldersRefreshInterval, topHoldersRetryInterval, app.topHoldersQueryContext)
	}()
}

// topHoldersQueryContext returns a read-only context over the latest committed
// state with no gas limit: the scan reads every balance and delegation, and a
// query-gas-limit set for user queries must not cut it short.
func (app *EVMD) topHoldersQueryContext() (sdk.Context, error) {
	ctx, err := app.CreateQueryContext(0, false)
	if err != nil {
		return sdk.Context{}, err
	}
	return ctx.WithGasMeter(storetypes.NewInfiniteGasMeter()), nil
}

// stopTopHoldersRefresher stops the refresher and waits for an in-flight
// rebuild to finish, so it never reads the stores after they are closed.
func (app *EVMD) stopTopHoldersRefresher() {
	if app.topHoldersStop == nil {
		return
	}
	app.topHoldersStop()
	<-app.topHoldersDone
	app.topHoldersStop = nil
}
