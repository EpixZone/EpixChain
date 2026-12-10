package types_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/grpc-ecosystem/grpc-gateway/runtime"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/cosmos/evm/x/vrf/types"
)

// routeRecorder is a query client and a query server that records which
// method a REST request reached.
type routeRecorder struct{ called string }

func (r *routeRecorder) getBeacon(in *types.QueryGetBeaconRequest) (*types.QueryGetBeaconResponse, error) {
	r.called = "GetBeacon"
	return &types.QueryGetBeaconResponse{Beacon: &types.RandomBeacon{Height: in.Height}}, nil
}

func (r *routeRecorder) latestBeacon() (*types.QueryLatestBeaconResponse, error) {
	r.called = "LatestBeacon"
	return &types.QueryLatestBeaconResponse{Beacon: &types.RandomBeacon{Height: 7}}, nil
}

func (r *routeRecorder) params() (*types.QueryParamsResponse, error) {
	r.called = "Params"
	return &types.QueryParamsResponse{Params: types.DefaultParams()}, nil
}

type recordingClient struct{ *routeRecorder }

func (c recordingClient) GetBeacon(_ context.Context, in *types.QueryGetBeaconRequest, _ ...grpc.CallOption) (*types.QueryGetBeaconResponse, error) {
	return c.getBeacon(in)
}

func (c recordingClient) LatestBeacon(_ context.Context, _ *types.QueryLatestBeaconRequest, _ ...grpc.CallOption) (*types.QueryLatestBeaconResponse, error) {
	return c.latestBeacon()
}

func (c recordingClient) Params(_ context.Context, _ *types.QueryParamsRequest, _ ...grpc.CallOption) (*types.QueryParamsResponse, error) {
	return c.params()
}

type recordingServer struct{ *routeRecorder }

func (s recordingServer) GetBeacon(_ context.Context, in *types.QueryGetBeaconRequest) (*types.QueryGetBeaconResponse, error) {
	return s.getBeacon(in)
}

func (s recordingServer) LatestBeacon(context.Context, *types.QueryLatestBeaconRequest) (*types.QueryLatestBeaconResponse, error) {
	return s.latestBeacon()
}

func (s recordingServer) Params(context.Context, *types.QueryParamsRequest) (*types.QueryParamsResponse, error) {
	return s.params()
}

// TestGatewayRoutes checks that every REST path reaches its own handler. The
// mux is built like the node's API server builds it: the first registered
// pattern that matches a path wins.
func TestGatewayRoutes(t *testing.T) {
	registrations := map[string]func(*runtime.ServeMux, *routeRecorder) error{
		"client": func(mux *runtime.ServeMux, rec *routeRecorder) error {
			return types.RegisterQueryHandlerClient(context.Background(), mux, recordingClient{rec})
		},
		"server": func(mux *runtime.ServeMux, rec *routeRecorder) error {
			return types.RegisterQueryHandlerServer(context.Background(), mux, recordingServer{rec})
		},
	}

	routes := []struct {
		path     string
		wantCode int
		wantCall string
	}{
		{"/vrf/v1/beacon/latest", http.StatusOK, "LatestBeacon"},
		{"/vrf/v1/beacon/5", http.StatusOK, "GetBeacon"},
		{"/vrf/v1/params", http.StatusOK, "Params"},
		{"/vrf/v1/beacon/notanumber", http.StatusBadRequest, ""},
	}

	for name, register := range registrations {
		t.Run(name, func(t *testing.T) {
			rec := &routeRecorder{}
			mux := runtime.NewServeMux(runtime.WithProtoErrorHandler(runtime.DefaultHTTPProtoErrorHandler))
			require.NoError(t, register(mux, rec))

			for _, route := range routes {
				rec.called = ""
				rr := httptest.NewRecorder()
				mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, route.path, nil))
				require.Equal(t, route.wantCode, rr.Code, "GET %s: %s", route.path, rr.Body.String())
				require.Equal(t, route.wantCall, rec.called, "GET %s", route.path)
			}
		})
	}
}
