package keeper_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/topholders/keeper"

	"cosmossdk.io/log/v2"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// TestRunRefresherSurvivesFailuresAndStops checks the background refresher
// retries when committed state is not ready, recovers a panicking rebuild
// instead of taking the node down, and exits when its context is cancelled.
func TestRunRefresherSurvivesFailuresAndStops(t *testing.T) {
	// nil bank/staking keepers make UpdateCache panic on its first read.
	k := keeper.NewKeeper(nil, nil, nil, "", nil, nil, nil, log.NewNopLogger())

	var calls atomic.Int32
	newCtx := func() (sdk.Context, error) {
		if calls.Add(1) == 1 {
			return sdk.Context{}, errors.New("not ready")
		}
		return sdk.Context{}.WithBlockHeight(1), nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		k.RunRefresher(ctx, time.Hour, time.Millisecond, newCtx)
	}()

	// Call 1 fails (not ready), call 2 panics inside UpdateCache, call 3
	// proves the loop kept going after the recovered panic.
	require.Eventually(t, func() bool { return calls.Load() >= 3 }, 5*time.Second, time.Millisecond)

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RunRefresher did not stop after its context was cancelled")
	}

	// Checked only once the refresher has stopped: while it runs, a rebuild
	// can be in flight and the flag is legitimately set for a moment.
	require.False(t, k.IsUpdating(), "a panicking rebuild must not leave the updating flag set")
}
