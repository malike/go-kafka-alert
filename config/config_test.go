package config

import (
	"fmt"
	"testing"
)

// ---------------------------------------------------------------------------
// Existing tests (unchanged)
// ---------------------------------------------------------------------------

func TestLoadConfiguration(t *testing.T) {
	LogLevel = "INFO"
	if AppConfiguration.SMTPConfig.EmailSender == "" {
		t.Errorf("Required configuration not loaded ")
		t.FailNow()
	}
	t.Log("Email Sender available as " + AppConfiguration.SMTPConfig.EmailSender)
}

func TestLoadConfigurationWithTemplates(t *testing.T) {
	if len(AppConfiguration.Templates) == 0 {
		t.Error("Required configuration not loaded. No Templates found ")
		t.FailNow()
	}
	t.Log(fmt.Sprintf("templates found '%d' ", len(AppConfiguration.Templates)))
	for k, v := range AppConfiguration.Templates {
		t.Log("Template ID '" + k + "' ==> " + v)
	}
}

func TestConfiguration_GetTemplate(t *testing.T) {
	if len(AppConfiguration.Templates) == 0 {
		t.Errorf("Required configuration not loaded. No Templates found ")
		t.FailNow()
	}
	var randomTemplateID string
	var randomTemplateContent string
	for k, v := range AppConfiguration.Templates {
		randomTemplateID = k
		randomTemplateContent = v
		break
	}
	templateContent := AppConfiguration.GetTemplate(randomTemplateID)
	if templateContent != randomTemplateContent {
		t.Errorf("Could not fetch template")
		t.FailNow()
	}
	t.Log("Template ID '" + randomTemplateID + "' matched its content '" + randomTemplateContent + "'")
}

func BenchmarkConfiguration_GetTemplate(b *testing.B) {
	for i := 0; i < b.N; i++ {
		var randomTemplateID string
		for k := range AppConfiguration.Templates {
			randomTemplateID = k
			break
		}
		AppConfiguration.GetTemplate(randomTemplateID)
	}
}

// ---------------------------------------------------------------------------
// New tests — GetKafkaListeners (Issue #1: multiple Kafka listeners)
// ---------------------------------------------------------------------------

// TestGetKafkaListeners_FallbackToSingle verifies backward compatibility:
// when kafkaListeners is not set, GetKafkaListeners returns a slice with
// the single legacy kafkaConfig entry.
func TestGetKafkaListeners_FallbackToSingle(t *testing.T) {
	cfg := Configuration{
		KafkaConfig: KafkaConfig{
			BootstrapServers: "localhost:9092",
			KafkaTopic:       "go-kafka-event-stream",
			KafkaGroupID:     "consumerGroupOne",
			KafkaTimeout:     5000,
		},
		// KafkaListeners intentionally not set → fallback expected
	}

	listeners := cfg.GetKafkaListeners()

	if len(listeners) != 1 {
		t.Fatalf("Expected 1 listener (fallback), got %d", len(listeners))
	}
	if listeners[0].BootstrapServers != "localhost:9092" {
		t.Errorf("Expected BootstrapServers 'localhost:9092', got '%s'", listeners[0].BootstrapServers)
	}
	if listeners[0].KafkaTopic != "go-kafka-event-stream" {
		t.Errorf("Expected KafkaTopic 'go-kafka-event-stream', got '%s'", listeners[0].KafkaTopic)
	}
	t.Log("Fallback to single legacy kafkaConfig: OK")
}

// TestGetKafkaListeners_MultipleListeners verifies that when kafkaListeners
// is set with N entries, all N configs are returned in order.
func TestGetKafkaListeners_MultipleListeners(t *testing.T) {
	cfg := Configuration{
		// KafkaConfig is present but should be ignored when KafkaListeners is set
		KafkaConfig: KafkaConfig{
			BootstrapServers: "ignored:9092",
			KafkaTopic:       "ignored-topic",
		},
		KafkaListeners: []KafkaConfig{
			{
				BootstrapServers: "kafka1:9092",
				KafkaTopic:       "topic-alerts",
				KafkaGroupID:     "group-alerts",
				KafkaTimeout:     5000,
			},
			{
				BootstrapServers: "kafka2:9092",
				KafkaTopic:       "topic-reports",
				KafkaGroupID:     "group-reports",
				KafkaTimeout:     5000,
			},
		},
	}

	listeners := cfg.GetKafkaListeners()

	if len(listeners) != 2 {
		t.Fatalf("Expected 2 listeners, got %d", len(listeners))
	}

	// First listener
	if listeners[0].BootstrapServers != "kafka1:9092" {
		t.Errorf("Listener 0: expected BootstrapServers 'kafka1:9092', got '%s'", listeners[0].BootstrapServers)
	}
	if listeners[0].KafkaTopic != "topic-alerts" {
		t.Errorf("Listener 0: expected KafkaTopic 'topic-alerts', got '%s'", listeners[0].KafkaTopic)
	}

	// Second listener
	if listeners[1].BootstrapServers != "kafka2:9092" {
		t.Errorf("Listener 1: expected BootstrapServers 'kafka2:9092', got '%s'", listeners[1].BootstrapServers)
	}
	if listeners[1].KafkaTopic != "topic-reports" {
		t.Errorf("Listener 1: expected KafkaTopic 'topic-reports', got '%s'", listeners[1].KafkaTopic)
	}

	t.Log("Multiple listeners returned correctly: OK")
}

// TestGetKafkaListeners_EmptyListenersFallback verifies that an explicitly
// set but empty KafkaListeners slice also falls back to the legacy config.
func TestGetKafkaListeners_EmptyListenersFallback(t *testing.T) {
	cfg := Configuration{
		KafkaConfig: KafkaConfig{
			BootstrapServers: "localhost:9092",
			KafkaTopic:       "fallback-topic",
			KafkaGroupID:     "fallback-group",
			KafkaTimeout:     5000,
		},
		KafkaListeners: []KafkaConfig{}, // explicitly empty
	}

	listeners := cfg.GetKafkaListeners()

	if len(listeners) != 1 {
		t.Fatalf("Expected 1 listener (empty slice fallback), got %d", len(listeners))
	}
	if listeners[0].KafkaTopic != "fallback-topic" {
		t.Errorf("Expected KafkaTopic 'fallback-topic', got '%s'", listeners[0].KafkaTopic)
	}
	t.Log("Empty kafkaListeners correctly falls back to kafkaConfig: OK")
}

// TestGetKafkaListeners_ListenersIgnoreLegacyConfig verifies that when
// kafkaListeners is set, the legacy kafkaConfig value is NOT included.
func TestGetKafkaListeners_ListenersIgnoreLegacyConfig(t *testing.T) {
	cfg := Configuration{
		KafkaConfig: KafkaConfig{
			BootstrapServers: "should-be-ignored:9092",
		},
		KafkaListeners: []KafkaConfig{
			{
				BootstrapServers: "real-kafka:9092",
				KafkaTopic:       "real-topic",
				KafkaGroupID:     "real-group",
				KafkaTimeout:     5000,
			},
		},
	}

	listeners := cfg.GetKafkaListeners()

	for _, l := range listeners {
		if l.BootstrapServers == "should-be-ignored:9092" {
			t.Errorf("Legacy kafkaConfig leaked into listeners when kafkaListeners was set")
		}
	}
	t.Log("Legacy kafkaConfig correctly ignored when kafkaListeners is defined: OK")
}

func BenchmarkGetKafkaListeners_Single(b *testing.B) {
	cfg := Configuration{
		KafkaConfig: KafkaConfig{BootstrapServers: "localhost:9092"},
	}
	for i := 0; i < b.N; i++ {
		cfg.GetKafkaListeners()
	}
}

func BenchmarkGetKafkaListeners_Multiple(b *testing.B) {
	cfg := Configuration{
		KafkaListeners: []KafkaConfig{
			{BootstrapServers: "kafka1:9092"},
			{BootstrapServers: "kafka2:9092"},
			{BootstrapServers: "kafka3:9092"},
		},
	}
	for i := 0; i < b.N; i++ {
		cfg.GetKafkaListeners()
	}
}