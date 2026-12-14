package bootstrap

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/OpenNSW/core/remote"
	"github.com/OpenNSW/core/telemetry"
	"github.com/stretchr/testify/require"
)

func TestNewRemoteManager_NilAndStartedTelemetry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)

	t.Run("nil provider works with no-op metrics", func(t *testing.T) {
		mgr, err := newRemoteManager(nil)
		require.NoError(t, err)
		require.NoError(t, mgr.SetServices(remote.ServiceConfig{
			ID:  "partner-api",
			URL: srv.URL,
		}))

		var resp map[string]bool
		require.NoError(t, mgr.Call(context.Background(), "partner-api", remote.Request{
			Method: http.MethodGet,
			Path:   "/ping",
		}, &resp))
		require.True(t, resp["ok"])
	})

	t.Run("started provider propagates traceparent and calls service", func(t *testing.T) {
		var sawTraceparent string
		traceSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sawTraceparent = r.Header.Get("Traceparent")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		}))
		t.Cleanup(traceSrv.Close)

		tel, err := telemetry.Start(context.Background(), telemetry.Config{ServiceName: "tnsw-test"})
		require.NoError(t, err)
		t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })

		mgr, err := newRemoteManager(tel)
		require.NoError(t, err)
		require.NoError(t, mgr.SetServices(remote.ServiceConfig{
			ID:  "partner-api",
			URL: traceSrv.URL,
		}))

		var resp map[string]bool
		require.NoError(t, mgr.Call(context.Background(), "partner-api", remote.Request{
			Method: http.MethodGet,
			Path:   "/ping",
		}, &resp))
		require.True(t, resp["ok"])
		require.NotEmpty(t, sawTraceparent, "expected telemetry.Provider.Transport to inject W3C traceparent")
	})
}
