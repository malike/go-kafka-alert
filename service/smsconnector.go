package service

import (
	"errors"
	"regexp"
	"strconv"
	"time"

	"github.com/malike/go-kafka-alert/config"
	"github.com/malike/go-kafka-alert/db"
	"github.com/sfreiberg/gotwilio"
)

// e164Regex validates international phone numbers in E.164 format.
// Valid examples : +15005550006, +233201234567, +33612345678
// Invalid        : 233201234567 (missing +), +1, abc
//
// Format : + followed by 7 to 15 digits (ITU-T E.164 spec).
var e164Regex = regexp.MustCompile(`^\+[1-9]\d{6,14}$`)

// EventForSMS handles the SMS delivery channel via Twilio.
type EventForSMS struct {
	TriggeredEvent db.Event
}

// ParseTemplate builds one Message per valid recipient for the SMS channel.
func (event EventForSMS) ParseTemplate() ([]db.Message, error) {
	var messages []db.Message

	if !CheckChannel(event.TriggeredEvent, "SMS") {
		config.Trace.Println("Dropping event ['" + event.TriggeredEvent.EventID + "']. SMS channel not supported.")
		return messages, errors.New("SMS channel not supported")
	}

	if len(event.TriggeredEvent.Recipient) == 0 {
		config.Trace.Println("Dropping event ['" + event.TriggeredEvent.EventID + "']. No recipient found.")
		return messages, errors.New("no recipients found")
	}

	messageContent, _ := ParseTemplateForMessage(event.TriggeredEvent, "SMS")

	for _, recipient := range event.TriggeredEvent.Recipient {
		if !validatePhone(recipient) {
			config.Error.Println("Phone number not valid (expected E.164 format e.g. +15005550006): ['" + recipient + "']")
			continue
		}
		dateCreated := time.Now()
		message := db.Message{
			AlertID:      strconv.Itoa(dateCreated.Nanosecond()) + recipient + event.TriggeredEvent.EventID,
			Subject:      event.TriggeredEvent.Subject,
			Reference:    event.TriggeredEvent.EventID + "SMS",
			Content:      messageContent,
			Recipient:    recipient,
			DateCreated:  dateCreated,
			UnmappedData: event.TriggeredEvent.UnmappedData,
			MessageID:    strconv.Itoa(dateCreated.Nanosecond()) + recipient + event.TriggeredEvent.EventID,
		}
		messages = append(messages, message)
	}
	return messages, nil
}

// SendMessage delivers an SMS via Twilio and returns the response status.
//
// Bug fix: the original code returned SUCCESS when smsEx != nil (i.e. when
// Twilio returned an exception), and FAILED otherwise — the logic was inverted.
// Corrected mapping:
//   - smsEx != nil  → Twilio reported an error        → FAILED
//   - smsEx == nil  → delivery accepted by Twilio      → SUCCESS
func (event EventForSMS) SendMessage(message db.Message) db.MessageResponse {
	if message.Content == "" {
		config.Error.Println("SMS SendMessage failed: message body is empty")
		return db.MessageResponse{
			Status:         config.FAILED,
			Response:       "MESSAGE HAS NO CONTENT",
			TimeOfResponse: time.Now(),
		}
	}

	if config.AppConfiguration.SmsConfig.UserName == "" ||
		config.AppConfiguration.SmsConfig.Password == "" ||
		config.AppConfiguration.SmsConfig.SenderName == "" {
		config.Error.Println("SMS SendMessage failed: Twilio config incomplete")
		return db.MessageResponse{
			Status:         config.FAILED,
			Response:       "SMS CONFIG NOT AVAILABLE",
			TimeOfResponse: time.Now(),
		}
	}

	twilio := gotwilio.NewTwilioClient(
		config.AppConfiguration.SmsConfig.UserName,
		config.AppConfiguration.SmsConfig.Password,
	)

	twilioResp, twilioErr, err := twilio.SendSMS(
		config.AppConfiguration.SmsConfig.SenderName,
		message.Recipient,
		message.Content,
		"", "",
	)

	// err is a Go-level transport/network error (not a Twilio API error)
	if err != nil {
		config.Error.Println("SMS network error for ['" + message.Recipient + "']: " + err.Error())
		return db.MessageResponse{
			Status:         config.FAILED,
			Response:       err.Error(),
			TimeOfResponse: time.Now(),
		}
	}

	// twilioErr != nil means the Twilio API returned an exception object —
	// this is an application-level failure (wrong number, bad credentials, etc.)
	// FIX: was incorrectly returning SUCCESS here in the original code.
	if twilioErr != nil {
		config.Error.Println("Twilio API error for ['" + message.Recipient + "']: " + twilioErr.Message)
		return db.MessageResponse{
			Status:         config.FAILED,
			Response:       twilioErr.Message,
			APIStatus:      strconv.Itoa(twilioErr.Status),
			TimeOfResponse: time.Now(),
		}
	}

	// twilioResp != nil and twilioErr == nil → message accepted by Twilio
	timeSent, err := twilioResp.DateSentAsTime()
	if err != nil {
		timeSent = time.Now()
	}
	config.Info.Println("SMS sent to ['" + message.Recipient + "']")
	return db.MessageResponse{
		Status:         config.SUCCESS,
		Response:       twilioResp.Body,
		APIStatus:      twilioResp.Status,
		TimeOfResponse: timeSent,
	}
}

// validatePhone checks that the phone number is in E.164 format.
//
// E.164 format: + followed by 7–15 digits, no spaces or dashes.
// Examples of valid numbers  : +15005550006, +233201234567
// Examples of invalid numbers: 233201234567, +1, +123456789012345678
//
// This replaces the original [0-9]+ regex which accepted any digit sequence,
// including local numbers without country code that Twilio would reject anyway.
func validatePhone(phone string) bool {
	return e164Regex.MatchString(phone)
}
