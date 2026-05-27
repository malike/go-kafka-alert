package service

import (
	"encoding/json"
	"errors"
	"strconv"

	"github.com/confluentinc/confluent-kafka-go/kafka"
	"github.com/malike/go-kafka-alert/config"
	"github.com/malike/go-kafka-alert/db"
)

// KafkaConsumer is the default single consumer (legacy entry point).
// For multi-listener support use NewKafkaConsumer(cfg) directly.
var KafkaConsumer = NewKafkaConsumer(config.AppConfiguration.KafkaConfig)

// GetEventFromKafkaStream reads one batch of events from the default consumer.
// For multi-listener support, use GetEventFromStream(consumer) instead.
func GetEventFromKafkaStream() ([]db.Event, error) {
	return GetEventFromStream(KafkaConsumer)
}

// GetEventFromStream reads one event batch from an explicit consumer.
// This is the preferred entry point when managing multiple listeners.
func GetEventFromStream(consumer *kafka.Consumer) ([]db.Event, error) {
	var event db.Event
	var events []db.Event

	if consumer == nil {
		return events, errors.New("kafka consumer is nil")
	}

	ev := <-consumer.Events()
	switch e := ev.(type) {
	case kafka.AssignedPartitions:
		config.Trace.Println(e.String())
		consumer.Assign(e.Partitions)

	case kafka.RevokedPartitions:
		config.Trace.Println(e.String())
		consumer.Unassign()

	case *kafka.Message:
		kafkaMessage := string(e.Value)
		config.Trace.Println("DEBUG: Received message " + kafkaMessage)

		err := json.Unmarshal([]byte(kafkaMessage), &event)
		if len(event.EventType) > 0 {
			events = append(events, event)
		}
		if err != nil {
			json.Unmarshal([]byte(kafkaMessage), &events) // nolint:errcheck
		}
		if len(events) == 0 {
			config.Error.Println("Error casting JSON: " + kafkaMessage)
		}
		return events, err

	case kafka.Error:
		config.Error.Println("Kafka error: " + e.Error())
		return events, errors.New("kafka error: " + e.Error())

	case kafka.PartitionEOF:
		config.Trace.Println("Reached " + e.String())
	}

	return events, nil
}

// NewKafkaConsumer creates a Kafka consumer for the given KafkaConfig.
//
// Issue #1: this function is now parameterised so main.go can spawn one
// independent consumer per entry in config.GetKafkaListeners().
func NewKafkaConsumer(cfg config.KafkaConfig) *kafka.Consumer {
	consumer, err := kafka.NewConsumer(&kafka.ConfigMap{
		"bootstrap.servers":               cfg.BootstrapServers,
		"group.id":                        cfg.KafkaGroupID,
		"session.timeout.ms":              cfg.KafkaTimeout,
		"go.events.channel.enable":        true,
		"go.application.rebalance.enable": true,
		"default.topic.config": kafka.ConfigMap{
			"auto.offset.reset": cfg.KafkaTopicConfig,
		},
	})
	if err != nil {
		config.Error.Println("Error creating consumer for topic '" + cfg.KafkaTopic + "': " + err.Error())
		return nil
	}

	if err := consumer.SubscribeTopics([]string{cfg.KafkaTopic}, nil); err != nil {
		config.Error.Println("Error subscribing to topic '" + cfg.KafkaTopic + "': " + err.Error())
		return nil
	}

	config.Trace.Println("Kafka consumer ready — topic: " + cfg.KafkaTopic +
		" | group: " + cfg.KafkaGroupID +
		" | brokers: " + cfg.BootstrapServers)
	return consumer
}

// EventProcessorForChannel dispatches events to their respective delivery channels.
//
// Issue #2: routing now uses event.Channel.IsEnabled() via CheckChannel,
// which understands both the new EventChannels struct and the legacy format.
// The WEBHOOK channel is routed to EventForAPI.
func EventProcessorForChannel(events []db.Event) {
	if len(events) == 0 {
		return
	}
	config.Info.Print("Processing " + strconv.Itoa(len(events)) + " event(s)")

	for _, event := range events {
		if CheckChannel(event, "SMS") {
			config.Info.Print("Processing " + event.EventID + " for SMS")
			ProcessEvent(EventForSMS{event})
		}
		if CheckChannel(event, "EMAIL") {
			config.Info.Print("Processing " + event.EventID + " for EMAIL")
			ProcessEvent(EventForEmail{event})
		}
		// "API" and "WEBHOOK" are aliases for the same channel (Issue #2)
		if CheckChannel(event, "API") || CheckChannel(event, "WEBHOOK") {
			config.Info.Print("Processing " + event.EventID + " for WEBHOOK/API")
			ProcessEvent(EventForAPI{event})
		}
	}
}

// ProcessEvent parses templates and sends all messages for one channel.
func ProcessEvent(eventForMessage EventForMessage) {
	messages, err := eventForMessage.ParseTemplate()
	if err != nil {
		config.Info.Print("Error parsing template: " + err.Error())
		return
	}
	for _, msg := range messages {
		msg.IndexMessage()                              // nolint:errcheck
		response := eventForMessage.SendMessage(msg)
		msg.UpdateResponse(msg.MessageID, response)    // nolint:errcheck
	}
}