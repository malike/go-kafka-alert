package service

import (
	"fmt"
	"testing"
	"time"

	"github.com/malike/go-kafka-alert/config"
	"github.com/malike/go-kafka-alert/db"
)

// fakeRecipient is a valid E.164 number used across tests.
var fakeRecipient = "+233201234567"

var fakeEvent = db.Event{
	EventID:   "eventid123456",
	EventType: "SUBSCRIPTION",
	UnmappedData: map[string]string{
		"Name":     "Malike",
		"ItemName": "Monthly Delivery of Awesomeness",
	},
	Recipient: []string{fakeRecipient},
	Channel: db.EventChannels{
		SMS: &db.ChannelConfig{},
	},
}

// ---------------------------------------------------------------------------
// validatePhone — E.164 format
// ---------------------------------------------------------------------------

func TestValidatePhone_ValidE164(t *testing.T) {
	valid := []string{
		"+15005550006",
		"+233201234567",
		"+33612345678",
		"+447911123456",
		"+819012345678",
	}
	for _, number := range valid {
		if !validatePhone(number) {
			t.Errorf("Expected valid E.164 number to pass: %s", number)
		}
	}
}

func TestValidatePhone_InvalidNumbers(t *testing.T) {
	invalid := []string{
		"233201234567",
		"0201234567",
		"+1",
		"+123",
		"+12345678901234567",
		"st.malike@gmail.com",
		"",
		"abcdefgh",
		"+0123456789",
		"+33 6 12 34 56 78",
		"+33-612-345-678",
	}
	for _, number := range invalid {
		if validatePhone(number) {
			t.Errorf("Expected invalid number to fail validation: %s", number)
		}
	}
}

// ---------------------------------------------------------------------------
// ParseTemplate
// ---------------------------------------------------------------------------

func TestParseTemplate_Success(t *testing.T) {
	fakeEvent.Channel = db.EventChannels{SMS: &db.ChannelConfig{}}
	fakeEvent.Recipient = []string{fakeRecipient}

	result, err := EventForSMS{fakeEvent}.ParseTemplate()
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if len(result) == 0 {
		t.Fatal("Expected at least one message, got 0")
	}
	if result[0].Content == "" {
		t.Error("Message content should not be empty")
	}
}

func TestParseTemplate_InvalidChannel(t *testing.T) {
	fakeEvent.Channel = db.EventChannels{Email: &db.ChannelConfig{}}
	_, err := EventForSMS{fakeEvent}.ParseTemplate()
	if err == nil {
		t.Error("Expected error when SMS channel not supported")
	}
}

func TestParseTemplate_NoRecipients(t *testing.T) {
	fakeEvent.Channel = db.EventChannels{SMS: &db.ChannelConfig{}}
	fakeEvent.Recipient = []string{}
	_, err := EventForSMS{fakeEvent}.ParseTemplate()
	if err == nil {
		t.Error("Expected error when recipients are empty")
	}
}

func TestParseTemplate_SkipsInvalidE164Recipients(t *testing.T) {
	fakeEvent.Channel = db.EventChannels{SMS: &db.ChannelConfig{}}
	fakeEvent.Recipient = []string{
		fakeRecipient,
		"233241234567",
		"st.malike@gmail.com",
		"+233271234567",
	}
	msgs, err := EventForSMS{fakeEvent}.ParseTemplate()
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if len(msgs) != 2 {
		t.Errorf("Expected 2 messages (valid E.164 only), got %d", len(msgs))
	}
}

func TestParseTemplate_AllValidRecipients(t *testing.T) {
	fakeEvent.Channel = db.EventChannels{SMS: &db.ChannelConfig{}}
	fakeEvent.Recipient = []string{
		"+233201234567",
		"+233241234567",
		"+233271234567",
	}
	msgs, err := EventForSMS{fakeEvent}.ParseTemplate()
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if len(msgs) != len(fakeEvent.Recipient) {
		t.Errorf("Expected %d messages, got %d", len(fakeEvent.Recipient), len(msgs))
	}
}

func TestParseTemplate_MessageIDsAreUnique(t *testing.T) {
	fakeEvent.Channel = db.EventChannels{SMS: &db.ChannelConfig{}}
	fakeEvent.Recipient = []string{"+233201234567", "+233241234567"}
	msgs, _ := EventForSMS{fakeEvent}.ParseTemplate()
	if msgs[0].MessageID == msgs[1].MessageID {
		t.Error("MessageIDs should be unique across recipients")
	}
}

// ---------------------------------------------------------------------------
// SendMessage — bug fix tests
// ---------------------------------------------------------------------------

func TestSendMessage_EmptyContent(t *testing.T) {
	msg := db.Message{}
	response := EventForSMS{fakeEvent}.SendMessage(msg)
	if response.Status != config.FAILED {
		t.Errorf("Expected FAILED for empty content, got %s", response.Status)
	}
	if response.Response != "MESSAGE HAS NO CONTENT" {
		t.Errorf("Unexpected response: %s", response.Response)
	}
}

func TestSendMessage_MissingSMSConfig(t *testing.T) {
	prev := config.AppConfiguration.SmsConfig
	config.AppConfiguration.SmsConfig = config.SMSConfig{}
	defer func() { config.AppConfiguration.SmsConfig = prev }()

	msg := db.Message{Content: "test content", Recipient: fakeRecipient}
	response := EventForSMS{fakeEvent}.SendMessage(msg)
	if response.Status != config.FAILED {
		t.Errorf("Expected FAILED when SMS config is missing, got %s", response.Status)
	}
}

// TestSendMessage_BugFix_TwilioErrorReturnsFailed is the direct regression
// test for the inverted status bug.
//
// Original : twilioErr != nil → SUCCESS  ← BUG
// Fixed    : twilioErr != nil → FAILED   ← CORRECT
func TestSendMessage_BugFix_TwilioErrorReturnsFailed(t *testing.T) {
	prev := config.AppConfiguration.SmsConfig
	config.AppConfiguration.SmsConfig = config.SMSConfig{
		UserName:   "",
		Password:   "",
		SenderName: "",
	}
	defer func() { config.AppConfiguration.SmsConfig = prev }()

	msg := db.Message{
		Content:   "regression test for inverted status bug",
		Recipient: fakeRecipient,
	}
	response := EventForSMS{fakeEvent}.SendMessage(msg)

	if response.Status != config.FAILED {
		t.Errorf(
			"BUG REGRESSION: expected FAILED when Twilio config is invalid, got %s.\n"+
				"Original code returned SUCCESS when twilioErr != nil — this catches that regression.",
			response.Status,
		)
	}
}

func TestSendMessage_ContentEmptyDirectly(t *testing.T) {
	msg := db.Message{
		AlertID:     "1234",
		Content:     "",
		DateCreated: time.Now(),
		Recipient:   fakeRecipient,
	}
	response := EventForSMS{fakeEvent}.SendMessage(msg)
	if response.Status == config.SUCCESS {
		t.Error("Empty message should not return SUCCESS")
	}
}

func TestSendMessage_LiveTwilio(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping live Twilio test in short mode")
	}
	fakeEvent.Channel = db.EventChannels{SMS: &db.ChannelConfig{}}
	fakeEvent.Recipient = []string{"+233208358615"}
	smsEvent := EventForSMS{fakeEvent}
	msgs, err := smsEvent.ParseTemplate()
	if err != nil || len(msgs) == 0 {
		t.Fatal("Failed to parse template for live test")
	}
	response := smsEvent.SendMessage(msgs[0])
	if response.Status != config.SUCCESS {
		t.Errorf(fmt.Sprintf("Expected SUCCESS, got %s: %s", response.Status, response.Response))
	}
}

// ---------------------------------------------------------------------------
// Benchmarks
// ---------------------------------------------------------------------------

func BenchmarkValidatePhone(b *testing.B) {
	for i := 0; i < b.N; i++ {
		validatePhone("+233201234567")
	}
}

func BenchmarkParseTemplateForMessageSMS(b *testing.B) {
	fakeEvent.Channel = db.EventChannels{SMS: &db.ChannelConfig{}}
	fakeEvent.Recipient = []string{fakeRecipient}
	for i := 0; i < b.N; i++ {
		EventForSMS{fakeEvent}.ParseTemplate() // nolint:errcheck
	}
}

func BenchmarkSendMessage_ConfigGuard(b *testing.B) {
	prev := config.AppConfiguration.SmsConfig
	config.AppConfiguration.SmsConfig = config.SMSConfig{}
	defer func() { config.AppConfiguration.SmsConfig = prev }()
	msg := db.Message{Content: "bench", Recipient: fakeRecipient}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		EventForSMS{fakeEvent}.SendMessage(msg)
	}
}
