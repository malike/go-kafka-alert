package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/malike/go-kafka-alert/config"
	"github.com/malike/go-kafka-alert/db"
	"github.com/malike/go-kafka-alert/service"
)

func main() {
	// ── CLI flags ────────────────────────────────────────────────────────────
	logLevel          := flag.String("loglevel", "error", "Log level: trace, info, warn, error")
	name              := flag.String("name", "go-kafka-alert", "Application name")
	profileTerminal   := flag.String("profile", "", "Configuration profile (Spring Cloud Config)")
	configServerTerm  := flag.String("config", "http://localhost:8888", "Config server base URL")
	healthAddr        := flag.String("health", ":8080", "Address for the health check HTTP server")
	flag.Parse()

	config.LogLevel        = *logLevel
	config.ApplicationName = *name
	config.ConfigProfile   = *profileTerminal
	config.ConfigServer    = *configServerTerm

	// ── Load configuration ───────────────────────────────────────────────────
	if _, err := config.LoadConfiguration(); err != nil {
		config.Error.Println("Error loading config. Shutting down.")
		os.Exit(1)
	}

	// ── Connect to MongoDB ───────────────────────────────────────────────────
	if _, err := db.DialDB(); err != nil {
		config.Error.Println("Error connecting to database. Shutting down.")
		os.Exit(1)
	}

	// ── Graceful shutdown context ────────────────────────────────────────────
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// ── Health check server ──────────────────────────────────────────────────
	healthServer := service.NewHealthServer(*healthAddr)
	healthServer.Start()
	config.Info.Println("Health endpoints: GET " + *healthAddr + "/health  GET " + *healthAddr + "/ready")

	// ── Resolve listeners (Issue #1) ─────────────────────────────────────────
	listeners := config.AppConfiguration.GetKafkaListeners()
	config.Trace.Println("Starting " + strconv.Itoa(len(listeners)) + " Kafka listener(s)")
	config.Trace.Println("Templates loaded: " + strconv.Itoa(len(config.AppConfiguration.Templates)))
	config.Trace.Println("Workers: " + strconv.Itoa(config.AppConfiguration.Workers))

	// ── Spawn one goroutine per Kafka listener ───────────────────────────────
	var wg sync.WaitGroup
	for _, kafkaCfg := range listeners {
		wg.Add(1)
		go func(cfg config.KafkaConfig) {
			defer wg.Done()
			runListener(ctx, cfg)
		}(kafkaCfg)
	}

	// Block until shutdown signal
	<-ctx.Done()
	config.Info.Println("Shutdown signal received — draining listeners...")

	// Give listeners up to 15 s to finish in-flight work
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		config.Info.Println("All listeners stopped cleanly.")
	case <-shutdownCtx.Done():
		config.Warning.Println("Shutdown timeout reached — some messages may not have been processed.")
	}

	// Stop health server last so readiness probe fails during drain
	healthServer.Shutdown(shutdownCtx) // nolint:errcheck
	config.Info.Println("Goodbye.")
}

// runListener drives a single Kafka consumer until ctx is cancelled.
func runListener(ctx context.Context, cfg config.KafkaConfig) {
	consumer := service.NewKafkaConsumer(cfg)
	if consumer == nil {
		config.Error.Println("Failed to create consumer for topic '" + cfg.KafkaTopic + "'. Listener exiting.")
		return
	}
	defer func() {
		if err := consumer.Close(); err != nil {
			config.Error.Println("Error closing consumer for topic '" + cfg.KafkaTopic + "': " + err.Error())
		} else {
			config.Info.Println("Consumer closed cleanly for topic '" + cfg.KafkaTopic + "'")
		}
	}()

	workers := config.AppConfiguration.Workers
	if workers <= 0 {
		workers = 1
	}

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		events, err := service.GetEventFromStream(consumer)
		if err != nil {
			config.Error.Println("Stream error on topic '" + cfg.KafkaTopic + "': " + err.Error())
			continue
		}
		if len(events) == 0 {
			continue
		}

		if len(events) <= workers {
			go service.EventProcessorForChannel(events)
		} else {
			batchSize := len(events) / workers
			currentPointer := 0
			for i := 1; i <= workers; i++ {
				var batch []db.Event
				if i == workers {
					batch = events[currentPointer:]
				} else {
					batch = events[currentPointer : currentPointer+batchSize]
				}
				go service.EventProcessorForChannel(batch)
				currentPointer += batchSize
			}
		}
	}
}