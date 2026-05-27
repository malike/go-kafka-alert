package db

import (
	"encoding/json"
	"testing"
)

// ---------------------------------------------------------------------------
// EventChannels.IsEnabled
// ---------------------------------------------------------------------------

func TestEventChannels_IsEnabled_SMS(t *testing.T) {
	ec := EventChannels{SMS: &ChannelConfig{}}
	if !ec.IsEnabled("SMS") {
		t.Error("Expected SMS to be enabled")
	}
	if !ec.IsEnabled("sms") {
		t.Error("IsEnabled should be case-insensitive")
	}
	if ec.IsEnabled("EMAIL") {
		t.Error("EMAIL should not be enabled")
	}
}

func TestEventChannels_IsEnabled_Email(t *testing.T) {
	ec := EventChannels{Email: &ChannelConfig{}}
	if !ec.IsEnabled("EMAIL") {
		t.Error("Expected EMAIL to be enabled")
	}
	if !ec.IsEnabled("email") {
		t.Error("IsEnabled should be case-insensitive")
	}
	if ec.IsEnabled("SMS") {
		t.Error("SMS should not be enabled")
	}
}

func TestEventChannels_IsEnabled_Webhook_BothAliases(t *testing.T) {
	ec := EventChannels{Webhook: &ChannelConfig{}}
	if !ec.IsEnabled("API") {
		t.Error("Expected API alias to match Webhook channel")
	}
	if !ec.IsEnabled("WEBHOOK") {
		t.Error("Expected WEBHOOK to be enabled")
	}
	if !ec.IsEnabled("webhook") {
		t.Error("IsEnabled should be case-insensitive")
	}
}

func TestEventChannels_IsEnabled_NilChannels(t *testing.T) {
	ec := EventChannels{} // all nil
	for _, ch := range []string{"SMS", "EMAIL", "API", "WEBHOOK", "UNKNOWN"} {
		if ec.IsEnabled(ch) {
			t.Errorf("Expected channel %s to be disabled on empty EventChannels", ch)
		}
	}
}

// ---------------------------------------------------------------------------
// EventChannels.GetConfig
// ---------------------------------------------------------------------------

func TestEventChannels_GetConfig_ReturnsConfig(t *testing.T) {
	cfg := &ChannelConfig{AppURL: "https://hook.example.com", AppKey: "secret"}
	ec := EventChannels{Webhook: cfg}

	got := ec.GetConfig("API")
	if got == nil {
		t.Fatal("Expected non-nil ChannelConfig for API/Webhook")
	}
	if got.AppURL != "https://hook.example.com" {
		t.Errorf("Unexpected AppURL: %s", got.AppURL)
	}
	if got.AppKey != "secret" {
		t.Errorf("Unexpected AppKey: %s", got.AppKey)
	}
}

func TestEventChannels_GetConfig_NilWhenDisabled(t *testing.T) {
	ec := EventChannels{SMS: &ChannelConfig{}}
	if ec.GetConfig("EMAIL") != nil {
		t.Error("Expected nil for disabled channel")
	}
	if ec.GetConfig("UNKNOWN") != nil {
		t.Error("Expected nil for unknown channel")
	}
}

// ---------------------------------------------------------------------------
// JSON round-trip — new structured format
// ---------------------------------------------------------------------------

func TestEventChannels_UnmarshalJSON_NewFormat_AllChannels(t *testing.T) {
	raw := `{
		"sms":     {},
		"email":   {},
		"webhook": {"appURL": "https://hook.io", "appKey": "k123"}
	}`
	var ec EventChannels
	if err := json.Unmarshal([]byte(raw), &ec); err != nil {
		t.Fatalf("UnmarshalJSON error: %v", err)
	}
	if !ec.IsEnabled("SMS") {
		t.Error("SMS should be enabled")
	}
	if !ec.IsEnabled("EMAIL") {
		t.Error("EMAIL should be enabled")
	}
	if !ec.IsEnabled("WEBHOOK") {
		t.Error("WEBHOOK should be enabled")
	}
	if ec.Webhook.AppURL != "https://hook.io" {
		t.Errorf("Unexpected webhook AppURL: %s", ec.Webhook.AppURL)
	}
	if ec.Webhook.AppKey != "k123" {
		t.Errorf("Unexpected webhook AppKey: %s", ec.Webhook.AppKey)
	}
}

func TestEventChannels_UnmarshalJSON_NewFormat_PartialChannels(t *testing.T) {
	raw := `{"email": {}}`
	var ec EventChannels
	if err := json.Unmarshal([]byte(raw), &ec); err != nil {
		t.Fatalf("UnmarshalJSON error: %v", err)
	}
	if !ec.IsEnabled("EMAIL") {
		t.Error("EMAIL should be enabled")
	}
	if ec.IsEnabled("SMS") {
		t.Error("SMS should NOT be enabled")
	}
	if ec.IsEnabled("WEBHOOK") {
		t.Error("WEBHOOK should NOT be enabled")
	}
}

// ---------------------------------------------------------------------------
// JSON round-trip — legacy map[string]bool format (backward compat)
// ---------------------------------------------------------------------------

func TestEventChannels_UnmarshalJSON_LegacyFormat_SMS(t *testing.T) {
	raw := `{"SMS": true}`
	var ec EventChannels
	if err := json.Unmarshal([]byte(raw), &ec); err != nil {
		t.Fatalf("UnmarshalJSON error: %v", err)
	}
	if !ec.IsEnabled("SMS") {
		t.Error("SMS should be enabled from legacy format")
	}
	if ec.IsEnabled("EMAIL") {
		t.Error("EMAIL should NOT be enabled")
	}
}

func TestEventChannels_UnmarshalJSON_LegacyFormat_MultiChannel(t *testing.T) {
	raw := `{"SMS": true, "EMAIL": true}`
	var ec EventChannels
	if err := json.Unmarshal([]byte(raw), &ec); err != nil {
		t.Fatalf("UnmarshalJSON error: %v", err)
	}
	if !ec.IsEnabled("SMS") {
		t.Error("SMS should be enabled")
	}
	if !ec.IsEnabled("EMAIL") {
		t.Error("EMAIL should be enabled")
	}
	if ec.IsEnabled("WEBHOOK") {
		t.Error("WEBHOOK should NOT be enabled")
	}
}

func TestEventChannels_UnmarshalJSON_LegacyFormat_FalseIsDisabled(t *testing.T) {
	raw := `{"SMS": false, "EMAIL": true}`
	var ec EventChannels
	if err := json.Unmarshal([]byte(raw), &ec); err != nil {
		t.Fatalf("UnmarshalJSON error: %v", err)
	}
	if ec.IsEnabled("SMS") {
		t.Error("SMS with false should NOT be enabled")
	}
	if !ec.IsEnabled("EMAIL") {
		t.Error("EMAIL should be enabled")
	}
}

func TestEventChannels_UnmarshalJSON_LegacyFormat_APIAlias(t *testing.T) {
	raw := `{"API": true}`
	var ec EventChannels
	if err := json.Unmarshal([]byte(raw), &ec); err != nil {
		t.Fatalf("UnmarshalJSON error: %v", err)
	}
	if !ec.IsEnabled("API") {
		t.Error("API alias should map to Webhook channel")
	}
	if !ec.IsEnabled("WEBHOOK") {
		t.Error("WEBHOOK should also be enabled via API alias")
	}
}

// ---------------------------------------------------------------------------
// MarshalJSON — always emits new format
// ---------------------------------------------------------------------------

func TestEventChannels_MarshalJSON_NewFormat(t *testing.T) {
	ec := EventChannels{
		SMS:   &ChannelConfig{},
		Email: &ChannelConfig{EmailFrom: "me@example.com"},
	}
	data, err := json.Marshal(ec)
	if err != nil {
		t.Fatalf("MarshalJSON error: %v", err)
	}

	// Re-parse to verify shape
	var m map[string]interface{}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("Could not parse marshalled output: %v", err)
	}
	if _, ok := m["sms"]; !ok {
		t.Error("Expected 'sms' key in marshalled output")
	}
	if _, ok := m["email"]; !ok {
		t.Error("Expected 'email' key in marshalled output")
	}
	if _, ok := m["webhook"]; ok {
		t.Error("'webhook' should be omitted when nil")
	}
}

func TestEventChannels_MarshalJSON_LegacyDecodedReencodesAsNew(t *testing.T) {
	// Decode legacy format
	raw := `{"SMS": true, "EMAIL": true}`
	var ec EventChannels
	if err := json.Unmarshal([]byte(raw), &ec); err != nil {
		t.Fatalf("Unmarshal error: %v", err)
	}

	// Re-encode → should be new format
	data, err := json.Marshal(ec)
	if err != nil {
		t.Fatalf("Marshal error: %v", err)
	}

	var m map[string]interface{}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("Could not parse re-encoded output: %v", err)
	}

	// New format uses lowercase keys
	if _, ok := m["sms"]; !ok {
		t.Error("Expected lowercase 'sms' key after re-encoding legacy format")
	}
	if _, ok := m["email"]; !ok {
		t.Error("Expected lowercase 'email' key after re-encoding legacy format")
	}
	// Old uppercase keys must not appear
	if _, ok := m["SMS"]; ok {
		t.Error("Uppercase 'SMS' should not appear in new format output")
	}
}

// ---------------------------------------------------------------------------
// Full Event round-trip
// ---------------------------------------------------------------------------

func TestEvent_UnmarshalJSON_NewChannelFormat(t *testing.T) {
	raw := `{
		"eventId": "evt-001",
		"subject": "Test",
		"eventType": "SUBSCRIPTION",
		"recipient": ["user@example.com"],
		"channel": {
			"email": {},
			"webhook": {"appURL": "https://hook.io", "appKey": "abc"}
		},
		"unmappedData": {"Name": "Alice"}
	}`

	var event Event
	if err := json.Unmarshal([]byte(raw), &event); err != nil {
		t.Fatalf("Event unmarshal error: %v", err)
	}
	if event.EventID != "evt-001" {
		t.Errorf("Unexpected EventID: %s", event.EventID)
	}
	if !event.Channel.IsEnabled("EMAIL") {
		t.Error("EMAIL should be enabled")
	}
	if !event.Channel.IsEnabled("WEBHOOK") {
		t.Error("WEBHOOK should be enabled")
	}
	if event.Channel.IsEnabled("SMS") {
		t.Error("SMS should NOT be enabled")
	}
	if event.Channel.Webhook.AppURL != "https://hook.io" {
		t.Errorf("Unexpected webhook URL: %s", event.Channel.Webhook.AppURL)
	}
}

func TestEvent_UnmarshalJSON_LegacyChannelFormat(t *testing.T) {
	// Existing events published with the old format must still deserialize.
	raw := `{
		"eventId": "evt-legacy",
		"subject": "Legacy Test",
		"eventType": "SUBSCRIPTION",
		"recipient": ["st.malike@gmail.com"],
		"channel": {"SMS": true, "EMAIL": true},
		"unmappedData": {}
	}`

	var event Event
	if err := json.Unmarshal([]byte(raw), &event); err != nil {
		t.Fatalf("Legacy event unmarshal error: %v", err)
	}
	if !event.Channel.IsEnabled("SMS") {
		t.Error("SMS should be enabled in legacy event")
	}
	if !event.Channel.IsEnabled("EMAIL") {
		t.Error("EMAIL should be enabled in legacy event")
	}
}

// ---------------------------------------------------------------------------
// Benchmarks
// ---------------------------------------------------------------------------

func BenchmarkEventChannels_IsEnabled(b *testing.B) {
	ec := EventChannels{SMS: &ChannelConfig{}, Email: &ChannelConfig{}}
	for i := 0; i < b.N; i++ {
		ec.IsEnabled("SMS")
		ec.IsEnabled("EMAIL")
		ec.IsEnabled("WEBHOOK")
	}
}

func BenchmarkEventChannels_UnmarshalJSON_NewFormat(b *testing.B) {
	raw := []byte(`{"sms":{},"email":{},"webhook":{"appURL":"https://h.io","appKey":"k"}}`)
	for i := 0; i < b.N; i++ {
		var ec EventChannels
		json.Unmarshal(raw, &ec) // nolint:errcheck
	}
}

func BenchmarkEventChannels_UnmarshalJSON_LegacyFormat(b *testing.B) {
	raw := []byte(`{"SMS":true,"EMAIL":true}`)
	for i := 0; i < b.N; i++ {
		var ec EventChannels
		json.Unmarshal(raw, &ec) // nolint:errcheck
	}
}
