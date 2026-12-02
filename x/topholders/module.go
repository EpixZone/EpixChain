// Package topholders serves a node-local rich list (top holders by liquid +
// bonded + unbonding balance) over gRPC and REST.
//
// It is deliberately NOT an SDK module. It is switched on per node in app.toml
// (topholders.enable), so anything it did inside consensus would make the
// nodes that enable it compute a different app hash. When it was a module it
// sat in the ModuleManager, so every governance upgrade's RunMigrations added
// "topholders" to the stored module version map on those nodes only. Its cache
// is rebuilt off the block path from committed state (see
// keeper.RunRefresher), and its query service is registered directly on the
// app's gRPC query router.
package topholders

import (
	"context"

	"github.com/grpc-ecosystem/grpc-gateway/runtime"

	"github.com/cosmos/evm/x/topholders/types"

	"github.com/cosmos/cosmos-sdk/client"
)

// RegisterGRPCGatewayRoutes registers the REST (gRPC gateway) routes for the
// top holders query service.
func RegisterGRPCGatewayRoutes(clientCtx client.Context, mux *runtime.ServeMux) error {
	return types.RegisterQueryHandlerClient(context.Background(), mux, types.NewQueryClient(clientCtx))
}
