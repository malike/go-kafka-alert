package service

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func newTestHealthServer() *HealthServer {
	return NewHealthServer(":0")
}

func getJSON(t *testing.T, handler http.HandlerFunc, path string) (*http.Response, HealthResponse) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	handler(w, req)
	resp := w.Result()
	var body HealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("Failed to decode response body: %v", err)
	}
	resp.Body.Close()
	return resp, body
}

func newLocalListener() (net.Listener, error) {
	return net.Listen("tcp", "127.0.0.1:0")
}

// ---------------------------------------------------------------------------
// /health — liveness
// ---------------------------------------------------------------------------

func TestHandleLiveness_Returns200(t *testing.T) {
	h := newTestHealthServer()
	resp, body := getJSON(t, h.handleLiveness, "/health")

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected 200, got %d", resp.StatusCode)
	}
	if body.Status != statusOK {
		t.Errorf("Expected status 'ok', got '%s'", body.Status)
	}
	if body.Timestamp == "" {
		t.Error("Timestamp should not be empty")
	}
	if _, ok := body.Checks["process"]; !ok {
		t.Error("Expected 'process' key in checks")
	}
}

func TestHandleLiveness_MethodNotAllowed(t *testing.T) {
	h := newTestHealthServer()
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		req := httptest.NewRequest(method, "/health", nil)
		w := httptest.NewRecorder()
		h.handleLiveness(w, req)
		if w.Result().StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("Expected 405 for %s, got %d", method, w.Result().StatusCode)
		}
	}
}

func TestHandleLiveness_ContentTypeJSON(t *testing.T) {
	h := newTestHealthServer()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	h.handleLiveness(w, req)
	ct := w.Result().Header.Get("Content-Type")
	if ct != "application/json" {
		t.Errorf("Expected Content-Type application/json, got %s", ct)
	}
}

func TestHandleLiveness_TimestampIsRFC3339(t *testing.T) {
	h := newTestHealthServer()
	_, body := getJSON(t, h.handleLiveness, "/health")
	if _, err := time.Parse(time.RFC3339, body.Timestamp); err != nil {
		t.Errorf("Timestamp is not valid RFC3339: %s", body.Timestamp)
	}
}

// ---------------------------------------------------------------------------
// /ready — readiness
// ---------------------------------------------------------------------------

func TestHandleReadiness_Returns200Or503(t *testing.T) {
	h := newTestHealthServer()
	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	w := httptest.NewRecorder()
	h.handleReadiness(w, req)
	status := w.Result().StatusCode
	if status != http.StatusOK && status != http.StatusServiceUnavailable {
		t.Errorf("Expected 200 or 503, got %d", status)
	}
}

func TestHandleReadiness_ResponseShape(t *testing.T) {
	h := newTestHealthServer()
	_, body := getJSON(t, h.handleReadiness, "/ready")

	if body.Status == "" {
		t.Error("Status field should not be empty")
	}
	if body.Timestamp == "" {
		t.Error("Timestamp should not be empty")
	}
	if body.Checks == nil {
		t.Error("Checks map should not be nil")
	}
	if _, ok := body.Checks["mongodb"]; !ok {
		t.Error("Expected 'mongodb' key in checks")
	}
	if _, ok := body.Checks["kafka"]; !ok {
		t.Error("Expected 'kafka' key in checks")
	}
}

func TestHandleReadiness_EachCheckHasStatus(t *testing.T) {
	h := newTestHealthServer()
	_, body := getJSON(t, h.handleReadiness, "/ready")
	for name, check := range body.Checks {
		if check.Status == "" {
			t.Errorf("Check '%s' has empty status", name)
		}
		t.Logf("Check '%s': status=%s latency=%s error=%s",
			name, check.Status, check.Latency, check.Error)
	}
}

func TestHandleReadiness_MethodNotAllowed(t *testing.T) {
	h := newTestHealthServer()
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		req := httptest.NewRequest(method, "/ready", nil)
		w := httptest.NewRecorder()
		h.handleReadiness(w, req)
		if w.Result().StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("Expected 405 for %s, got %d", method, w.Result().StatusCode)
		}
	}
}

// ---------------------------------------------------------------------------
// net_dialer
// ---------------------------------------------------------------------------

func TestNetDialer_SuccessWithMockServer(t *testing.T) {
	ln, err := newLocalListener()
	if err != nil {
		t.Fatalf("Could not start test listener: %v", err)
	}
	defer ln.Close()

	d := &net_dialer{}
	if err := d.check(ln.Addr().String(), time.Second); err != nil {
		t.Errorf("Expected successful dial to local server, got: %v", err)
	}
}

func TestNetDialer_FailsWhenServerUnreachable(t *testing.T) {
	d := &net_dialer{}
	err := d.check("127.0.0.1:1", 200*time.Millisecond)
	if err == nil {
		t.Error("Expected error dialing unreachable address, got nil")
	}
}

func TestNetDialer_UsesFirstBrokerFromList(t *testing.T) {
	var dialledAddr string
	d := &net_dialer{
		dialFunc: func(network, address string, timeout time.Duration) (net.Conn, error) {
			dialledAddr = address
			return nil, nil
		},
	}
	d.check("kafka1:9092,kafka2:9092,kafka3:9092", time.Second) // nolint:errcheck
	if dialledAddr != "kafka1:9092" {
		t.Errorf("Expected to dial 'kafka1:9092', dialled '%s'", dialledAddr)
	}
}

func TestNetDialer_EmptyBootstrapServers(t *testing.T) {
	d := &net_dialer{}
	if err := d.check("", time.Second); err == nil {
		t.Error("Expected error for empty bootstrap servers")
	}
}

// ---------------------------------------------------------------------------
// HealthServer lifecycle
// ---------------------------------------------------------------------------

func TestHealthServer_StartAndShutdown(t *testing.T) {
	h := NewHealthServer(":0")
	h.Start()
	time.Sleep(20 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := h.Shutdown(ctx); err != nil {
		t.Errorf("Shutdown returned error: %v", err)
	}
}

func TestHealthServer_ShutdownNilServerIsSafe(t *testing.T) {
	h := &HealthServer{}
	if err := h.Shutdown(context.Background()); err != nil {
		t.Errorf("Shutdown on nil server should be safe, got: %v", err)
	}
}

func TestHealthServer_StartIsIdempotent(t *testing.T) {
	h := NewHealthServer(":0")
	h.Start()
	h.Start() // second call must be no-op via sync.Once
	time.Sleep(20 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	h.Shutdown(ctx) // nolint:errcheck
}

// ---------------------------------------------------------------------------
// Benchmarks
// ---------------------------------------------------------------------------

func BenchmarkHandleLiveness(b *testing.B) {
	h := newTestHealthServer()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		h.handleLiveness(w, req)
	}
}
