package evmd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"cosmossdk.io/log/v2"
	"cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/server/api"
	"github.com/cosmos/cosmos-sdk/std"
	sdk "github.com/cosmos/cosmos-sdk/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
)

// fakeBankQueryClient answers SupplyOf and records what it was asked.
type fakeBankQueryClient struct {
	banktypes.QueryClient
	denoms []string
}

func (c *fakeBankQueryClient) SupplyOf(_ context.Context, in *banktypes.QuerySupplyOfRequest, _ ...grpc.CallOption) (*banktypes.QuerySupplyOfResponse, error) {
	c.denoms = append(c.denoms, in.Denom)
	return &banktypes.QuerySupplyOfResponse{Amount: sdk.NewCoin(in.Denom, math.NewInt(12345))}, nil
}

// matchedRoute returns the path template of the route that serves url.
func matchedRoute(t *testing.T, router *mux.Router, url string) string {
	t.Helper()
	var match mux.RouteMatch
	require.True(t, router.Match(httptest.NewRequest(http.MethodGet, url, nil), &match), "no route for %s", url)
	require.NotNil(t, match.Route)
	template, err := match.Route.GetPathTemplate()
	require.NoError(t, err)
	return template
}

// The supply proxy must leave the standard bank supply/by_denom query to the
// gRPC gateway and only answer for the two denominations it knows.
func TestBankSupplyProxyDoesNotShadowSupplyByDenom(t *testing.T) {
	interfaceRegistry := codectypes.NewInterfaceRegistry()
	std.RegisterInterfaces(interfaceRegistry)
	banktypes.RegisterInterfaces(interfaceRegistry)
	clientCtx := client.Context{}.
		WithCodec(codec.NewProtoCodec(interfaceRegistry)).
		WithInterfaceRegistry(interfaceRegistry)

	apiSvr := api.New(clientCtx, log.NewNopLogger(), nil)

	bankClient := &fakeBankQueryClient{}
	require.NoError(t, banktypes.RegisterQueryHandlerClient(context.Background(), apiSvr.GRPCGatewayRouter, bankClient))

	// The same order as on a node: RegisterAPIRoutes adds the proxy, then the
	// API server mounts the gRPC gateway as the catch-all when it starts.
	RegisterBankSupplyProxy(apiSvr.Router, clientCtx)
	const gateway = "/"
	apiSvr.Router.PathPrefix(gateway).Handler(apiSvr.GRPCGatewayRouter)

	for _, denom := range []string{
		"aepix",
		"epix",
		"ibc/27394FB092D2ECCD56123C74F36E4C1F926001CEADA9CA97EA622B25F41E5EB2",
		"doesnotexist",
	} {
		url := "/cosmos/bank/v1beta1/supply/by_denom?denom=" + denom
		require.Equal(t, gateway, matchedRoute(t, apiSvr.Router, url), url)

		bankClient.denoms = nil
		rec := httptest.NewRecorder()
		apiSvr.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, []string{denom}, bankClient.denoms, "the bank query must get the denom from the query string")
		require.Contains(t, rec.Body.String(), `"12345"`)
	}

	// The proxy still serves its two denominations.
	require.Equal(t, bankSupplyProxyRoute, matchedRoute(t, apiSvr.Router, "/cosmos/bank/v1beta1/supply/aepix"))
	require.Equal(t, bankSupplyProxyRoute, matchedRoute(t, apiSvr.Router, "/cosmos/bank/v1beta1/supply/epix"))

	// Everything else under the prefix goes to the gateway.
	for _, url := range []string{
		"/cosmos/bank/v1beta1/supply",
		"/cosmos/bank/v1beta1/supply/aepixx",
		"/cosmos/bank/v1beta1/supply/xepix",
		"/cosmos/bank/v1beta1/supply/by_denom",
		"/cosmos/bank/v1beta1/denoms_metadata",
	} {
		require.Equal(t, gateway, matchedRoute(t, apiSvr.Router, url), url)
	}
}
