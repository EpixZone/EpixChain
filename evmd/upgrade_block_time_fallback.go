//go:build v080_blocktime_fallback

package evmd

import (
	cmtstate "github.com/cometbft/cometbft/state"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// acceptOldBlockTimeAtPendingUpgrade is the fallback build's half of the
// "invalid block time" recovery for the v0.8.0 upgrade.
//
// The block at the upgrade height is built under CometBFT v0.39, whose block
// time is the median over every precommit that is not absent. CometBFT v0.40
// counts only precommits for the block and rejects any other time. If the
// last commit in the upgrade block holds a nil precommit that shifts the
// median, the stock v0.8.0 binary cannot replay that block and stops with
// "invalid block time".
//
// When this node is exactly one block short of the v0.8.0 upgrade height, the
// fallback build (make build-v080-blocktime-fallback, which patches CometBFT)
// lets that one block validate with the v0.39 median. Once the upgrade has
// run, the plan is gone from state, this does nothing, and the stock binary
// can take over at any restart.
func (app *EVMD) acceptOldBlockTimeAtPendingUpgrade(ctx sdk.Context) {
	plan, err := app.UpgradeKeeper.GetUpgradePlan(ctx)
	if err != nil || plan.Name != UpgradeName_v0_8_0 || plan.Height != app.LastBlockHeight()+1 {
		return
	}

	cmtstate.AcceptV039MedianTimeAt(plan.Height)
	app.Logger().Info(
		"block time fallback: the block at the v0.8.0 upgrade height may carry the CometBFT v0.39 median time",
		"height", plan.Height,
	)
}
