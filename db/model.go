package db

import (
	"encoding/json"
	"strings"
	"time"

	"gopkg.in/mgo.v2/bson"
)

// ---------------------------------------------------------------------------
// Channel configuration — Issue #2
//
// The event channel field moves from a flat map[string]bool to a structured
// type where each channel key can carry its own optional configuration
// (webhook URL, API key, custom sender, …).
//
// Wire format requested by the issue:
//
//   "channel": {
//     "webhook": {
//       "appURL": "http://url.",
//       "appKey": "Malike"
//     },
//     "sms": {},
//     "email": {}
//   }
//
// Backward-compatibility:
//   The old format was map[string]bool — e.g. {"EMAIL": true, "SMS": true}.
//   EventChannels implements json.Unmarshaler to accept BOTH formats so
//   existing events already stored/published keep working without migration.
// ---------------------------------------------------------------------------

// ChannelConfig holds optional per-channel delivery configuration.
// All fields are optional; an empty struct means "enabled with global config".
type ChannelConfig struct {
	// Webhook / API fields
	AppURL string `json:"appURL,omitempty" bson:"appURL,omitempty"`
	AppKey string `json:"appKey,omitempty" bson:"appKey,omitempty"`

	// SMS overrides (future use — e.g. custom sender number per event)
	SMSFrom string `json:"smsFrom,omitempty" bson:"smsFrom,omitempty"`

	// Email overrides (future use — e.g. reply-to per event)
	EmailFrom string `json:"emailFrom,omitempty" bson:"emailFrom,omitempty"`
}

// EventChannels defines which delivery channels are active for an Event
// and carries their optional inline configuration.
//
// A nil pointer means the channel is disabled.
// A non-nil pointer (even &ChannelConfig{}) means the channel is enabled.
type EventChannels struct {
	SMS     *ChannelConfig `json:"sms,omitempty"     bson:"sms,omitempty"`
	Email   *ChannelConfig `json:"email,omitempty"   bson:"email,omitempty"`
	Webhook *ChannelConfig `json:"webhook,omitempty" bson:"webhook,omitempty"`
}

// IsEnabled reports whether the named channel is active.
// Channel names are case-insensitive ("SMS", "sms", "Sms" all work).
func (ec EventChannels) IsEnabled(channel string) bool {
	switch strings.ToUpper(channel) {
	case "SMS":
		return ec.SMS != nil
	case "EMAIL":
		return ec.Email != nil
	case "API", "WEBHOOK":
		return ec.Webhook != nil
	}
	return false
}

// GetConfig returns the ChannelConfig for the named channel, or nil if
// the channel is not enabled.
func (ec EventChannels) GetConfig(channel string) *ChannelConfig {
	switch strings.ToUpper(channel) {
	case "SMS":
		return ec.SMS
	case "EMAIL":
		return ec.Email
	case "API", "WEBHOOK":
		return ec.Webhook
	}
	return nil
}

// UnmarshalJSON implements json.Unmarshaler so EventChannels can decode
// both the new structured format AND the legacy map[string]bool format.
//
// New format (Issue #2):
//
//	{"sms": {}, "email": {}, "webhook": {"appURL": "...", "appKey": "..."}}
//
// Legacy format (backward compat):
//
//	{"SMS": true, "EMAIL": true}
func (ec *EventChannels) UnmarshalJSON(data []byte) error {
	// ── Try new structured format first ─────────────────────────────────────
	type structured struct {
		SMS     *ChannelConfig `json:"sms"`
		Email   *ChannelConfig `json:"email"`
		Webhook *ChannelConfig `json:"webhook"`
	}
	var s structured
	if err := json.Unmarshal(data, &s); err == nil {
		// At least one typed field is present → new format
		if s.SMS != nil || s.Email != nil || s.Webhook != nil {
			ec.SMS = s.SMS
			ec.Email = s.Email
			ec.Webhook = s.Webhook
			return nil
		}
	}

	// ── Fall back to legacy map[string]bool ──────────────────────────────────
	var legacy map[string]bool
	if err := json.Unmarshal(data, &legacy); err != nil {
		return err
	}
	for k, v := range legacy {
		if !v {
			continue
		}
		switch strings.ToUpper(k) {
		case "SMS":
			ec.SMS = &ChannelConfig{}
		case "EMAIL":
			ec.Email = &ChannelConfig{}
		case "API", "WEBHOOK":
			ec.Webhook = &ChannelConfig{}
		}
	}
	return nil
}

// MarshalJSON implements json.Marshaler so EventChannels always serialises
// to the new structured format — even if it was decoded from the legacy one.
func (ec EventChannels) MarshalJSON() ([]byte, error) {
	type structured struct {
		SMS     *ChannelConfig `json:"sms,omitempty"`
		Email   *ChannelConfig `json:"email,omitempty"`
		Webhook *ChannelConfig `json:"webhook,omitempty"`
	}
	return json.Marshal(structured{
		SMS:     ec.SMS,
		Email:   ec.Email,
		Webhook: ec.Webhook,
	})
}

// ---------------------------------------------------------------------------
// Core domain models
// ---------------------------------------------------------------------------

// Event represents a notification event consumed from Apache Kafka.
type Event struct {
	EventID      string            `json:"eventId,omitempty"`
	Subject      string            `json:"subject"`
	Channel      EventChannels     `json:"channel"`
	Recipient    []string          `json:"recipient"`
	UnmappedData map[string]string `json:"unmappedData"`
	EventType    string            `json:"eventType"`
	Description  string            `json:"description"`
	DateCreated  time.Time         `json:"dateCreated,omitempty"`
}

// Message is the persisted record of a single notification attempt.
type Message struct {
	ID              bson.ObjectId     `bson:"_id,omitempty"`
	MessageID       string            `bson:"messageId,omitempty"`
	Reference       string            `bson:"reference,omitempty"`
	AlertID         string            `bson:"alertId,omitempty"`
	UnmappedData    map[string]string `json:"unmappedData"`
	Subject         string            `bson:"subject,omitempty"`
	Content         string            `bson:"content,omitempty"`
	Recipient       string            `bson:"recipient,omitempty"`
	FileAttached    string            `bson:"fileAttached,omitempty"`
	MessageResponse MessageResponse   `bson:"messageResponse,omitempty"`
	DateCreated     time.Time         `bson:"dateCreated,omitempty"`
}

// MessageResponse records the outcome of a single delivery attempt.
type MessageResponse struct {
	Response       string    `bson:"response,omitempty"`
	Status         string    `bson:"status,omitempty"`
	APIStatus      string    `bson:"apiStatus,omitempty"`
	TimeOfResponse time.Time `bson:"timeOfResponse,omitempty"`
}
