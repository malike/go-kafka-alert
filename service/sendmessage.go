package service

import (
	"strings"

	"github.com/malike/go-kafka-alert/db"
)

// EventForMessage is the interface every delivery channel must implement.
type EventForMessage interface {
	ParseTemplate() ([]db.Message, error)
	SendMessage(message db.Message) db.MessageResponse
}

// CheckChannel reports whether the named channel is enabled for the event.
// Channel names are case-insensitive.
//
// This function is kept for backward compatibility with existing callers
// (smsconnector, emailconnector, kafkastream, tests).
// New code should prefer GetChannelConfig when it needs the config too.
func CheckChannel(event db.Event, channel string) bool {
	return event.Channel.IsEnabled(strings.ToUpper(channel))
}

// GetChannelConfig returns the ChannelConfig for the named channel, or nil
// if the channel is not enabled for this event.
//
// Use this when you need both the enabled check AND any inline config
// (e.g. a per-event webhook URL set via the Issue #2 channel format).
//
// Example:
//
//	cfg := GetChannelConfig(event, "WEBHOOK")
//	if cfg != nil && cfg.AppURL != "" {
//	    // use per-event webhook URL
//	}
func GetChannelConfig(event db.Event, channel string) *db.ChannelConfig {
	return event.Channel.GetConfig(strings.ToUpper(channel))
}
