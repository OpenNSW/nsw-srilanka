package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OpenNSW/core/cors"
	"github.com/OpenNSW/core/httputil"
	nswaudit "github.com/OpenNSW/core/platform/audit"
	"github.com/OpenNSW/core/telemetry"
	"github.com/OpenNSW/nsw-srilanka/cmd/server/config"
	oteltrace "go.opentelemetry.io/otel/trace"
)

func TestErrorResponseCorrelationIDMatchesTraceID(t *testing.T) {
	// The correlationId returned to a client must equal the trace_id in server
	// logs and the X-Trace-ID header, or a client-reported ID can't be looked up.
	restoreStartupGlobals(t)

	tel, err := telemetry.Start(context.Background(), telemetry.Config{})
	if err != nil {
		t.Fatalf("telemetry.Start: %v", err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })

	var logOutput bytes.Buffer
	configureLogging(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelInfo}}, &logOutput)

	var got httputil.ErrorResponse
	var traceID string

	h := tel.Handler("test", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceID = telemetry.TraceID(r.Context())
		slog.InfoContext(r.Context(), "handling request")
		httputil.Error(w, r, http.StatusNotFound, "not found")
	}))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/test", nil))

	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if traceID == "" {
		t.Fatal("middleware did not set a trace ID")
	}
	if got.CorrelationID != traceID {
		t.Fatalf("correlationId %q does not match trace_id %q", got.CorrelationID, traceID)
	}
	if hdr := w.Header().Get(telemetry.TraceIDHeader); hdr != traceID {
		t.Fatalf("%s header %q does not match trace_id %q", telemetry.TraceIDHeader, hdr, traceID)
	}
	if !strings.Contains(logOutput.String(), "trace_id="+traceID) {
		t.Fatalf("expected server log to contain trace_id=%s, got: %s", traceID, logOutput.String())
	}
}

func TestConfigureLoggingAddSourceTiedToDebugLevel(t *testing.T) {
	prevDefault := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prevDefault) })

	var debugOutput bytes.Buffer
	configureLogging(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelDebug}}, &debugOutput)
	slog.Info("test message")
	if !strings.Contains(debugOutput.String(), "source=") {
		t.Errorf("expected source location in log output at debug level, got: %s", debugOutput.String())
	}

	var infoOutput bytes.Buffer
	configureLogging(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelInfo}}, &infoOutput)
	slog.Info("test message")
	if strings.Contains(infoOutput.String(), "source=") {
		t.Errorf("expected no source location in log output at info level, got: %s", infoOutput.String())
	}
}

// alwaysEnabled records every Handle. It reports every level as enabled, the
// same way otelslog does, so a missing level filter would accept DEBUG.
// WithAttrs is retained so category=audit from LogSink is visible on records.
type alwaysEnabled struct {
	levels   *[]slog.Level
	attrs    *[]map[string]string
	traceIDs *[]string
	bound    map[string]string
}

func newAlwaysEnabled() *alwaysEnabled {
	levels := []slog.Level{}
	attrs := []map[string]string{}
	traceIDs := []string{}
	return &alwaysEnabled{levels: &levels, attrs: &attrs, traceIDs: &traceIDs, bound: map[string]string{}}
}

func (h *alwaysEnabled) Enabled(context.Context, slog.Level) bool { return true }

func (h *alwaysEnabled) Handle(ctx context.Context, r slog.Record) error {
	*h.levels = append(*h.levels, r.Level)
	*h.traceIDs = append(*h.traceIDs, telemetry.TraceID(ctx))
	got := map[string]string{}
	for k, v := range h.bound {
		got[k] = v
	}
	r.Attrs(func(a slog.Attr) bool {
		got[a.Key] = a.Value.String()
		return true
	})
	*h.attrs = append(*h.attrs, got)
	return nil
}

func (h *alwaysEnabled) WithAttrs(attrs []slog.Attr) slog.Handler {
	bound := map[string]string{}
	for k, v := range h.bound {
		bound[k] = v
	}
	for _, a := range attrs {
		bound[a.Key] = a.Value.String()
	}
	return &alwaysEnabled{levels: h.levels, attrs: h.attrs, traceIDs: h.traceIDs, bound: bound}
}

func (h *alwaysEnabled) WithGroup(string) slog.Handler { return h }

func TestConfigureLoggingExtrasHonorLogLevel(t *testing.T) {
	prevDefault := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prevDefault) })

	extra := newAlwaysEnabled()
	configureLogging(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelInfo}}, io.Discard, extra)

	if slog.Default().Enabled(context.Background(), slog.LevelDebug) {
		t.Fatal("debug enabled at info log level")
	}
	slog.Debug("hidden")
	slog.Info("shown")
	if len(*extra.levels) != 1 || (*extra.levels)[0] != slog.LevelInfo {
		t.Fatalf("extra handler levels = %v, want [INFO]", *extra.levels)
	}
}

func TestLogSinkExportsOnlyViaOTLPHandler(t *testing.T) {
	prevDefault := slog.Default()
	t.Cleanup(func() {
		slog.SetDefault(prevDefault)
	})

	record := nswaudit.Record{
		EventType:  nswaudit.EventTask,
		Action:     nswaudit.ActionUpdate,
		Status:     nswaudit.StatusSuccess,
		ActorType:  nswaudit.ActorMember,
		ActorID:    "u1",
		TargetType: nswaudit.TargetTask,
		TargetID:   "t1",
	}

	var processLog bytes.Buffer
	extra := newAlwaysEnabled()
	configureLogging(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelInfo}}, &processLog, extra)

	nilSink := nswaudit.NewLogSink(nil)
	nilSink.Write(context.Background(), record)
	if processLog.Len() != 0 || len(*extra.attrs) != 0 {
		t.Fatalf("nil LogSink wrote somewhere: process=%q export=%v", processLog.String(), *extra.attrs)
	}

	sink := nswaudit.NewLogSink(slog.New(auditExportHandler(
		&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelInfo}},
		extra,
	)))
	sink.Write(context.Background(), record)

	if strings.Contains(processLog.String(), "category=audit") || strings.Contains(processLog.String(), `"audit"`) {
		t.Fatalf("audit line reached the process log: %s", processLog.String())
	}
	var auditRecords int
	for _, attrs := range *extra.attrs {
		if attrs["category"] == nswaudit.Category {
			auditRecords++
		}
	}
	if auditRecords != 1 {
		t.Fatalf("export handler audit records = %d, want 1", auditRecords)
	}

	// Audit ignores server.logLevel: a warn process level still exports.
	extraWarn := newAlwaysEnabled()
	warnSink := nswaudit.NewLogSink(slog.New(auditExportHandler(
		&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelWarn}},
		extraWarn,
	)))
	warnSink.Write(context.Background(), record)
	var warnAudit int
	for _, attrs := range *extraWarn.attrs {
		if attrs["category"] == nswaudit.Category {
			warnAudit++
		}
	}
	if warnAudit != 1 {
		t.Fatalf("audit at warn logLevel exported %d, want 1", warnAudit)
	}
}

func TestLogAuditExportStatus(t *testing.T) {
	prevDefault := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prevDefault) })

	var warnBuf bytes.Buffer
	configureLogging(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelWarn}}, &warnBuf)
	logAuditExportStatus(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelWarn}}, false)
	if !strings.Contains(warnBuf.String(), "otel log export is off") {
		t.Fatalf("missing export-off warning: %s", warnBuf.String())
	}
	if strings.Contains(warnBuf.String(), "server.logLevel is above info") {
		t.Fatalf("audit must not warn about logLevel: %s", warnBuf.String())
	}

	var errorBuf bytes.Buffer
	configureLogging(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelError}}, &errorBuf)
	logAuditExportStatus(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelError}}, false)
	if !strings.Contains(errorBuf.String(), "otel log export is off") {
		t.Fatalf("export-off warning dropped at error level: %s", errorBuf.String())
	}

	var noExport bytes.Buffer
	configureLogging(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelInfo}}, &noExport)
	logAuditExportStatus(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelInfo}}, false)
	if !strings.Contains(noExport.String(), "otel log export is off") {
		t.Fatalf("missing export-off warning: %s", noExport.String())
	}

	var infoBuf bytes.Buffer
	configureLogging(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelInfo}}, &infoBuf)
	logAuditExportStatus(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelInfo}}, true)
	if infoBuf.Len() != 0 {
		t.Fatalf("warning when export is on at info: %s", infoBuf.String())
	}
}

func TestConfigureLoggingStampsSystemCategory(t *testing.T) {
	prevDefault := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prevDefault) })

	var buf bytes.Buffer
	configureLogging(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelInfo}}, &buf)
	slog.Info("ops line")
	if !strings.Contains(buf.String(), "category=system") {
		t.Fatalf("plain slog missing category=system: %s", buf.String())
	}
}

func TestConfigureLoggingExtrasReceiveSpanContext(t *testing.T) {
	prevDefault := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prevDefault) })

	extra := newAlwaysEnabled()
	configureLogging(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelInfo}}, io.Discard, extra)

	traceID, err := oteltrace.TraceIDFromHex("0102030405060708090a0b0c0d0e0f10")
	if err != nil {
		t.Fatalf("parse trace ID: %v", err)
	}
	ctx := oteltrace.ContextWithSpanContext(context.Background(), oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID: traceID,
		SpanID:  oteltrace.SpanID{1},
	}))
	slog.InfoContext(ctx, "handled")

	if len(*extra.traceIDs) != 1 {
		t.Fatalf("extra records = %d, want 1", len(*extra.traceIDs))
	}
	if (*extra.traceIDs)[0] != traceID.String() {
		t.Fatalf("trace_id = %q, want %q", (*extra.traceIDs)[0], traceID.String())
	}
}

func TestIsHealthProbe(t *testing.T) {
	tests := []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, "/health", true},
		{http.MethodHead, "/health", true},
		{http.MethodPost, "/health", false},
		{http.MethodGet, "/api/v1/health", false},
	}
	for _, tc := range tests {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		if got := isHealthProbe(req); got != tc.want {
			t.Errorf("isHealthProbe(%s %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestWrapHTTPHandler_TracesAndLogsMatchedRoute(t *testing.T) {
	restoreStartupGlobals(t)

	tel, err := telemetry.Start(context.Background(), telemetry.Config{})
	if err != nil {
		t.Fatalf("telemetry.Start: %v", err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })

	var logOutput bytes.Buffer
	configureLogging(&config.Config{Server: config.ServerConfig{LogLevel: slog.LevelInfo}}, &logOutput)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/v1/items/{id}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	h := wrapHTTPHandler(tel, &cors.Config{}, mux)

	// Health probe skips server span and systemlog.
	healthRec := httptest.NewRecorder()
	h.ServeHTTP(healthRec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if healthRec.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", healthRec.Code)
	}
	if got := healthRec.Header().Get(telemetry.TraceIDHeader); got != "" {
		t.Fatalf("health %s = %q, want empty", telemetry.TraceIDHeader, got)
	}
	if logOutput.Len() != 0 {
		t.Fatalf("health probe logged unexpectedly: %s", logOutput.String())
	}

	// API request gets trace span, X-Trace-ID header, and systemlog with trace_id and matched pattern.
	apiRec := httptest.NewRecorder()
	h.ServeHTTP(apiRec, httptest.NewRequest(http.MethodGet, "/api/v1/items/42", nil))
	if apiRec.Code != http.StatusNoContent {
		t.Fatalf("api status = %d, want 204", apiRec.Code)
	}
	traceID := apiRec.Header().Get(telemetry.TraceIDHeader)
	if len(traceID) != 32 {
		t.Fatalf("api %s = %q, want 32 hex chars", telemetry.TraceIDHeader, traceID)
	}
	logged := logOutput.String()
	for _, want := range []string{
		"category=system",
		"trace_id=" + traceID,
		`pattern="GET /api/v1/items/{id}"`,
	} {
		if !strings.Contains(logged, want) {
			t.Errorf("systemlog missing %s; got: %s", want, logged)
		}
	}
}
