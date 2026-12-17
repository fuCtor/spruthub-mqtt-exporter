package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"spruthub-exporter/internal/config"
	"spruthub-exporter/internal/httpserver"
	"spruthub-exporter/internal/metrics"
	"spruthub-exporter/internal/model"
	"spruthub-exporter/internal/mqtt"
)

func main() {
	if err := run(); err != nil {
		slog.Error("exporter stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	state := model.New(cfg.Prefix, cfg.MaxCharacteristics, cfg.MaxPayload, cfg.Hidden)
	registry := prometheus.NewRegistry()
	registry.MustRegister(metrics.New(state))
	server := httpserver.New(cfg.HTTPAddr, state, registry)
	httpDone := make(chan error, 1)
	go func() { httpDone <- server.ListenAndServe() }()
	mqttDone := make(chan struct{})
	go func() {
		defer close(mqttDone)
		mqtt.Run(ctx, cfg, state, log)
	}()

	select {
	case <-ctx.Done():
	case err = <-httpDone:
		stop()
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	shutdownErr := server.Shutdown(shutdown)
	<-mqttDone
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return shutdownErr
}
