package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/malike/go-kafka-alert/config"
	"github.com/malike/go-kafka-alert/db"
)

const (
	apiMaxRetries  = 3
	apiRetryDelay  = 500 * time.Millisecond
	apiHTTPTimeout = 10 * time.Second
)

// httpClient is package-level so tests can swap it out with a custom transport.
var httpClient = &http.Client{Timeout: apiHTTPTimeout}

// EventForAPI handles the API/webhook delivery channel.
type EventForAPI struct {
	TriggeredEvent db.Event
}

// ParseTemplate builds the list of Message objects for the API channel.
// Each message carries the rendered template content and the webhook config
// resolved from the event's channel definition (Issue #2) with a fallback
// to the global WebhookConfig.
func (event EventForAPI) ParseTemplate() ([]db.Message, error) {
	var messages []db.Message

	if !CheckChannel(event.TriggeredEvent, "API") {
		config.Trace.Println("Dropping event ['" + event.TriggeredEvent.EventID + "']. API channel not supported.")
		return messages, errors.New("API channel not supported")
	}

	if len(event.TriggeredEvent.Recipient) == 0 {
		config.Trace.Println("Dropping event ['" + event.TriggeredEvent.EventID + "']. No recipient found.")
		return messages, errors.New("no recipients found")
	}

	content, err := ParseTemplateForMessage(event.TriggeredEvent, "API")
	if err != nil {
		return messages, err
	}

	for _, recipient := range event.TriggeredEvent.Recipient {
		now := time.Now()
		msg := db.Message{
			AlertID:      event.TriggeredEvent.EventID + "_API_" + recipient,
			MessageID:    now.Format("20060102150405.999999999") + recipient + event.TriggeredEvent.EventID,
			Reference:    event.TriggeredEvent.EventID + "API",
			Subject:      event.TriggeredEvent.Subject,
			Content:      content,
			Recipient:    recipient,
			DateCreated:  now,
			UnmappedData: event.TriggeredEvent.UnmappedData,
		}
		messages = append(messages, msg)
	}
	return messages, nil
}

// SendMessage POSTs the message payload to the configured webhook URL.
//
// Webhook URL & key resolution order (supports Issue #2 per-event config):
//  1. event.TriggeredEvent.Channel["API"] inline config  (future: EventChannels)
//  2. Global config.AppConfiguration.WebhookConfig       (current fallback)
//
// Retries up to apiMaxRetries times on network errors or 5xx responses,
// with a fixed apiRetryDelay between attempts.
func (event EventForAPI) SendMessage(message db.Message) db.MessageResponse {
	if message.Content == "" {
		config.Error.Println("API SendMessage failed: message body is empty")
		return db.MessageResponse{
			Status:         config.FAILED,
			Response:       "MESSAGE EMPTY",
			TimeOfResponse: time.Now(),
		}
	}

	// Resolve webhook target — falls back to global config.
	webhookURL, webhookKey := resolveWebhookConfig(event.TriggeredEvent)
	if webhookURL == "" {
		config.Error.Println("API SendMessage failed: no webhook URL configured")
		return db.MessageResponse{
			Status:         config.FAILED,
			Response:       "WEBHOOK URL NOT CONFIGURED",
			TimeOfResponse: time.Now(),
		}
	}

	payload, err := json.Marshal(message)
	if err != nil {
		config.Error.Println("API SendMessage failed: could not marshal payload: " + err.Error())
		return db.MessageResponse{
			Status:         config.FAILED,
			Response:       "PAYLOAD MARSHAL ERROR: " + err.Error(),
			TimeOfResponse: time.Now(),
		}
	}

	return sendWithRetry(webhookURL, webhookKey, payload, message.Recipient)
}

// resolveWebhookConfig returns the (url, key) to use for a given event.
// Placeholder for Issue #2 per-event channel config; currently falls back
// to the global WebhookConfig in all cases.
func resolveWebhookConfig(event db.Event) (string, string) {
	// TODO (Issue #2): when EventChannels is implemented, read inline config:
	//   if cfg := event.Channel.Webhook; cfg != nil && cfg.AppURL != "" {
	//       return cfg.AppURL, cfg.AppKey
	//   }
	return config.AppConfiguration.WebhookConfig.AppURL,
		config.AppConfiguration.WebhookConfig.AppKey
}

// sendWithRetry executes the HTTP POST and retries on transient failures.
func sendWithRetry(url, apiKey string, payload []byte, recipient string) db.MessageResponse {
	var lastErr string
	var lastStatus string

	for attempt := 1; attempt <= apiMaxRetries; attempt++ {
		resp, status, err := doPost(url, apiKey, payload)
		if err == nil && isSuccess(status) {
			config.Info.Printf("API webhook delivered to '%s' (status %s)", recipient, status)
			return db.MessageResponse{
				Status:         config.SUCCESS,
				Response:       resp,
				APIStatus:      status,
				TimeOfResponse: time.Now(),
			}
		}

		if err != nil {
			lastErr = err.Error()
			config.Warning.Printf("API attempt %d/%d failed for '%s': %s", attempt, apiMaxRetries, recipient, lastErr)
		} else {
			lastStatus = status
			config.Warning.Printf("API attempt %d/%d got non-2xx for '%s': %s", attempt, apiMaxRetries, recipient, status)
		}

		if attempt < apiMaxRetries {
			time.Sleep(apiRetryDelay)
		}
	}

	errMsg := lastErr
	if errMsg == "" {
		errMsg = "non-2xx response: " + lastStatus
	}
	config.Error.Printf("API webhook failed after %d attempts for '%s': %s", apiMaxRetries, recipient, errMsg)
	return db.MessageResponse{
		Status:         config.FAILED,
		Response:       errMsg,
		APIStatus:      lastStatus,
		TimeOfResponse: time.Now(),
	}
}

// doPost executes a single HTTP POST and returns (bodySnippet, statusCode, error).
func doPost(url, apiKey string, payload []byte) (string, string, error) {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("X-Api-Key", apiKey)
	}

	res, err := httpClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()

	statusText := res.Status
	return statusText, statusText, nil
}

// isSuccess returns true for HTTP 2xx status strings (e.g. "200 OK").
func isSuccess(status string) bool {
	if len(status) < 3 {
		return false
	}
	return status[0] == '2'
}