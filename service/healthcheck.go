package service

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/malike/go-kafka-alert/config"
	"gopkg.in/mgo.v2"
)

const (
	statusOK       = "ok"
	statusDegraded = "degraded"
	statusDown     = "down"

	defaultHealthAddr  = ":8080"
	healthCheckTimeout = 3 * time.Second
)

// ---------------------------------------------------------------------------
// Response types
// ---------------------------------------------------------------------------

// HealthResponse is the JSON body returned by /health and /ready.
type HealthResponse struct {
	Status    string                    `json:"status"`
	Timestamp string                    `json:"timestamp"`
	Version   string                    `json:"version,omitempty"`
	Checks    map[string]ComponentCheck `json:"checks"`
}

// ComponentCheck holds the result of a single dependency check.
type ComponentCheck struct {
	Status  string `json:"status"`
	Latency string `json:"latency,omitempty"`
	Error   string `json:"error,omitempty"`
}

// ---------------------------------------------------------------------------
// HealthServer
// ---------------------------------------------------------------------------

// HealthServer exposes /health and /ready over HTTP.
//
// /health — liveness probe  : always returns 200 if the process is running.
//
//	Used by Docker / Kubernetes to decide whether to restart.
//
// /ready  — readiness probe : returns 200 only when Kafka and MongoDB are
//
//	reachable. Used to decide whether to send traffic.
type HealthServer struct {
	addr     string
	server   *http.Server
	consumer interface{ String() string } // *kafka.Consumer satisfies this
	once     sync.Once
}

// NewHealthServer creates a HealthServer on the given address (e.g. ":8080").
// Pass the active Kafka consumer so the health check can probe it.
func NewHealthServer(addr string) *HealthServer {
	if addr == "" {
		addr = defaultHealthAddr
	}
	return &HealthServer{addr: addr}
}

// Start registers routes and begins serving in the background.
// It returns immediately; call Shutdown() to stop.
func (h *HealthServer) Start() {
	h.once.Do(func() {
		mux := http.NewServeMux()
		mux.HandleFunc("/health", h.handleLiveness)
		mux.HandleFunc("/ready", h.handleReadiness)
		mux.HandleFunc("/", h.handleNotFound)

		h.server = &http.Server{
			Addr:         h.addr,
			Handler:      mux,
			ReadTimeout:  5 * time.Second,
			WriteTimeout: 10 * time.Second,
			IdleTimeout:  30 * time.Second,
		}

		go func() {
			config.Info.Println("Health server listening on " + h.addr)
			if err := h.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				config.Error.Println("Health server error: " + err.Error())
			}
		}()
	})
}

// Shutdown gracefully stops the health server.
func (h *HealthServer) Shutdown(ctx context.Context) error {
	if h.server == nil {
		return nil
	}
	return h.server.Shutdown(ctx)
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

// handleLiveness — GET /health
// Always 200 as long as the process is alive.
func (h *HealthServer) handleLiveness(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	resp := HealthResponse{
		Status:    statusOK,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Checks:    map[string]ComponentCheck{"process": {Status: statusOK}},
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleReadiness — GET /ready
// Returns 200 only when all dependency checks pass.
// Returns 503 when any check fails (Kubernetes will stop sending traffic).
func (h *HealthServer) handleReadiness(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	checks := map[string]ComponentCheck{}
	overallStatus := statusOK

	// ── MongoDB check ────────────────────────────────────────────────────────
	mongoCheck := checkMongo()
	checks["mongodb"] = mongoCheck
	if mongoCheck.Status != statusOK {
		overallStatus = statusDegraded
	}

	// ── Kafka check ──────────────────────────────────────────────────────────
	kafkaCheck := checkKafka()
	checks["kafka"] = kafkaCheck
	if kafkaCheck.Status != statusOK {
		overallStatus = statusDegraded
	}

	resp := HealthResponse{
		Status:    overallStatus,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Checks:    checks,
	}

	httpStatus := http.StatusOK
	if overallStatus != statusOK {
		httpStatus = http.StatusServiceUnavailable
	}
	writeJSON(w, httpStatus, resp)
}

func (h *HealthServer) handleNotFound(w http.ResponseWriter, r *http.Request) {
	http.Error(w, "not found", http.StatusNotFound)
}

// ---------------------------------------------------------------------------
// Dependency checks
// ---------------------------------------------------------------------------

// checkMongo pings MongoDB and returns a ComponentCheck.
func checkMongo() ComponentCheck {
	start := time.Now()
	cfg := config.AppConfiguration.DbConfig

	dialInfo := &mgo.DialInfo{
		Addrs:    []string{cfg.MongoHost},
		Timeout:  healthCheckTimeout,
		Database: cfg.MongoDB,
		Username: cfg.MongoDBUsername,
		Password: cfg.MongoDBPassword,
	}

	session, err := mgo.DialWithInfo(dialInfo)
	if err != nil {
		return ComponentCheck{
			Status:  statusDown,
			Error:   err.Error(),
			Latency: time.Since(start).String(),
		}
	}
	defer session.Close()

	if err := session.Ping(); err != nil {
		return ComponentCheck{
			Status:  statusDown,
			Error:   err.Error(),
			Latency: time.Since(start).String(),
		}
	}

	return ComponentCheck{
		Status:  statusOK,
		Latency: time.Since(start).String(),
	}
}

// checkKafka verifies the bootstrap servers are reachable by attempting
// a metadata fetch with a short timeout.
//
// We use a raw TCP dial rather than creating a full consumer, which would
// be expensive and require a group ID. This is intentionally lightweight.
func checkKafka() ComponentCheck {
	start := time.Now()
	cfg := config.AppConfiguration.KafkaConfig

	if cfg.BootstrapServers == "" {
		return ComponentCheck{
			Status: statusDown,
			Error:  "bootstrap.servers not configured",
		}
	}

	// Attempt a TCP connection to the first bootstrap server
	// (sufficient to verify network reachability)
	dialer := &net_dialer{}
	if err := dialer.check(cfg.BootstrapServers, healthCheckTimeout); err != nil {
		return ComponentCheck{
			Status:  statusDown,
			Error:   err.Error(),
			Latency: time.Since(start).String(),
		}
	}

	return ComponentCheck{
		Status:  statusOK,
		Latency: time.Since(start).String(),
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		config.Error.Println("healthcheck: failed to encode response: " + err.Error())
	}
}
