package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/malike/go-kafka-alert/config"
	"github.com/malike/go-kafka-alert/db"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// newAPIEvent builds a test Event with the API channel enabled.
func newAPIEvent(recipients ...string) db.Event {
	if len(recipients) == 0 {
		recipients = []string{"https://webhook.example.com/notify"}
	}
	return db.Event{
		EventID:   "api-test-event-001",
		EventType: "SUBSCRIPTION",
		Subject:   "Test API alert",
		Channel: db.EventChannels{
			Webhook: &db.ChannelConfig{},
		},
		Recipient: recipients,
		UnmappedData: map[string]string{
			"Name":     "Malike",
			"ItemName": "Monthly Delivery of Awesomeness",
		},
	}
}

// stubWebhookServer creates a test HTTP server and wires it into the global
// config so apiconnector picks it up via resolveWebhookConfig.
// Returns the server and a cleanup func.
func stubWebhookServer(t *testing.T, statusCode int, recordCh chan<- []byte) (*httptest.Server, func()) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("expected Content-Type application/json, got %s", ct)
		}
		var buf = make([]byte, 0, 512)
		tmp := make([]byte, 512)
		for {
			n, err := r.Body.Read(tmp)
			buf = append(buf, tmp[:n]...)
			if err != nil {
				break
			}
		}
		if recordCh != nil {
			recordCh <- buf
		}
		w.WriteHeader(statusCode)
	}))

	// Point global webhook config at the stub server
	prev := config.AppConfiguration.WebhookConfig
	config.AppConfiguration.WebhookConfig = config.WebhookConfig{
		AppURL: srv.URL,
		AppKey: "test-key",
	}

	cleanup := func() {
		srv.Close()
		config.AppConfiguration.WebhookConfig = prev
	}
	return srv, cleanup
}

// ---------------------------------------------------------------------------
// ParseTemplate tests
// ---------------------------------------------------------------------------

func TestEventForAPI_ParseTemplate_Success(t *testing.T) {
	event := newAPIEvent("recipient-one", "recipient-two")
	apiEvent := EventForAPI{event}

	messages, err := apiEvent.ParseTemplate()

	if err != nil {
		t.Fatalf("ParseTemplate returned unexpected error: %v", err)
	}
	if len(messages) != 2 {
		t.Fatalf("Expected 2 messages, got %d", len(messages))
	}
	for i, msg := range messages {
		if msg.Content == "" {
			t.Errorf("Message %d: content should not be empty", i)
		}
		if msg.Recipient == "" {
			t.Errorf("Message %d: recipient should not be empty", i)
		}
		if msg.Reference != event.EventID+"API" {
			t.Errorf("Message %d: unexpected reference '%s'", i, msg.Reference)
		}
	}
}

func TestEventForAPI_ParseTemplate_ChannelNotSupported(t *testing.T) {
	event := newAPIEvent()
	event.Channel = db.EventChannels{
		SMS: &db.ChannelConfig{},
	} // API not set

	_, err := EventForAPI{event}.ParseTemplate()

	if err == nil {
		t.Fatal("Expected error when API channel not in event, got nil")
	}
}

func TestEventForAPI_ParseTemplate_NoRecipients(t *testing.T) {
	event := newAPIEvent()
	event.Recipient = []string{}

	_, err := EventForAPI{event}.ParseTemplate()

	if err == nil {
		t.Fatal("Expected error when recipients are empty, got nil")
	}
}

func TestEventForAPI_ParseTemplate_MessageIDUnique(t *testing.T) {
	event := newAPIEvent("r1", "r2", "r3")
	messages, err := EventForAPI{event}.ParseTemplate()
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	seen := map[string]bool{}
	for _, m := range messages {
		if seen[m.MessageID] {
			t.Errorf("Duplicate MessageID: %s", m.MessageID)
		}
		seen[m.MessageID] = true
	}
}

// ---------------------------------------------------------------------------
// SendMessage tests
// ---------------------------------------------------------------------------

func TestEventForAPI_SendMessage_Success(t *testing.T) {
	recordCh := make(chan []byte, 1)
	_, cleanup := stubWebhookServer(t, http.StatusOK, recordCh)
	defer cleanup()

	event := newAPIEvent("r1")
	msg := db.Message{
		AlertID:     "alert-001",
		MessageID:   "msg-001",
		Content:     "Test webhook payload",
		Recipient:   "r1",
		DateCreated: time.Now(),
	}

	response := EventForAPI{event}.SendMessage(msg)

	if response.Status != config.SUCCESS {
		t.Errorf("Expected SUCCESS, got %s (response: %s)", response.Status, response.Response)
	}

	// Verify the server actually received valid JSON
	select {
	case body := <-recordCh:
		var received db.Message
		if err := json.Unmarshal(body, &received); err != nil {
			t.Errorf("Server received invalid JSON: %v\nbody: %s", err, body)
		}
	case <-time.After(2 * time.Second):
		t.Error("Timed out waiting for webhook request")
	}
}

func TestEventForAPI_SendMessage_EmptyContent(t *testing.T) {
	event := newAPIEvent()
	msg := db.Message{} // no Content

	response := EventForAPI{event}.SendMessage(msg)

	if response.Status != config.FAILED {
		t.Errorf("Expected FAILED for empty content, got %s", response.Status)
	}
	if response.Response != "MESSAGE EMPTY" {
		t.Errorf("Unexpected response message: %s", response.Response)
	}
}

func TestEventForAPI_SendMessage_NoWebhookURL(t *testing.T) {
	// Override webhook URL to empty
	prev := config.AppConfiguration.WebhookConfig
	config.AppConfiguration.WebhookConfig = config.WebhookConfig{AppURL: "", AppKey: ""}
	defer func() { config.AppConfiguration.WebhookConfig = prev }()

	event := newAPIEvent()
	msg := db.Message{Content: "some content", Recipient: "r1"}

	response := EventForAPI{event}.SendMessage(msg)

	if response.Status != config.FAILED {
		t.Errorf("Expected FAILED when URL is empty, got %s", response.Status)
	}
}

func TestEventForAPI_SendMessage_ServerError_Retries(t *testing.T) {
	var callCount int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&callCount, 1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	prev := config.AppConfiguration.WebhookConfig
	config.AppConfiguration.WebhookConfig = config.WebhookConfig{AppURL: srv.URL, AppKey: "k"}
	defer func() { config.AppConfiguration.WebhookConfig = prev }()

	event := newAPIEvent()
	msg := db.Message{Content: "retry test", Recipient: "r1"}

	response := EventForAPI{event}.SendMessage(msg)

	if response.Status != config.FAILED {
		t.Errorf("Expected FAILED after all retries, got %s", response.Status)
	}
	if int(atomic.LoadInt32(&callCount)) != apiMaxRetries {
		t.Errorf("Expected %d retry attempts, got %d", apiMaxRetries, callCount)
	}
}

func TestEventForAPI_SendMessage_SuccessOnSecondAttempt(t *testing.T) {
	var callCount int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&callCount, 1)
		if n < 2 {
			w.WriteHeader(http.StatusServiceUnavailable) // first call fails
			return
		}
		w.WriteHeader(http.StatusOK) // second call succeeds
	}))
	defer srv.Close()

	prev := config.AppConfiguration.WebhookConfig
	config.AppConfiguration.WebhookConfig = config.WebhookConfig{AppURL: srv.URL, AppKey: "k"}
	defer func() { config.AppConfiguration.WebhookConfig = prev }()

	event := newAPIEvent()
	msg := db.Message{Content: "retry success test", Recipient: "r1"}

	response := EventForAPI{event}.SendMessage(msg)

	if response.Status != config.SUCCESS {
		t.Errorf("Expected SUCCESS on second attempt, got %s (response: %s)", response.Status, response.Response)
	}
	if int(atomic.LoadInt32(&callCount)) != 2 {
		t.Errorf("Expected 2 attempts, got %d", callCount)
	}
}

func TestEventForAPI_SendMessage_ApiKeyHeader(t *testing.T) {
	var receivedKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedKey = r.Header.Get("X-Api-Key")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	prev := config.AppConfiguration.WebhookConfig
	config.AppConfiguration.WebhookConfig = config.WebhookConfig{AppURL: srv.URL, AppKey: "super-secret-key"}
	defer func() { config.AppConfiguration.WebhookConfig = prev }()

	event := newAPIEvent()
	msg := db.Message{Content: "key test", Recipient: "r1"}

	EventForAPI{event}.SendMessage(msg)

	if receivedKey != "super-secret-key" {
		t.Errorf("Expected X-Api-Key 'super-secret-key', got '%s'", receivedKey)
	}
}

// ---------------------------------------------------------------------------
// Benchmarks
// ---------------------------------------------------------------------------

func BenchmarkEventForAPI_ParseTemplate(b *testing.B) {
	event := newAPIEvent("r1")
	apiEvent := EventForAPI{event}
	for i := 0; i < b.N; i++ {
		apiEvent.ParseTemplate() // nolint:errcheck
	}
}

func BenchmarkEventForAPI_SendMessage(b *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	prev := config.AppConfiguration.WebhookConfig
	config.AppConfiguration.WebhookConfig = config.WebhookConfig{AppURL: srv.URL, AppKey: "bench"}
	defer func() { config.AppConfiguration.WebhookConfig = prev }()

	event := newAPIEvent("r1")
	msg := db.Message{Content: "bench payload", Recipient: "r1"}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		EventForAPI{event}.SendMessage(msg)
	}
}
