package mqtt

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"

	"spruthub-exporter/internal/config"
	"spruthub-exporter/internal/model"
)

func Run(ctx context.Context, cfg config.Config, state *model.Model, log *slog.Logger) {
	delay := time.Second
	for ctx.Err() == nil {
		subscribed, err := runSession(ctx, cfg, state, log)
		if ctx.Err() != nil {
			return
		}
		if subscribed {
			delay = time.Second
		}
		log.Warn("MQTT session unavailable", "error", err, "retry_in", delay)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = min(2*delay, 30*time.Second)
	}
}

func runSession(ctx context.Context, cfg config.Config, state *model.Model, log *slog.Logger) (bool, error) {
	lost := make(chan error, 1)
	opts := paho.NewClientOptions().
		AddBroker(cfg.URL).
		SetLogger(slog.New(slog.DiscardHandler)).
		SetClientID(cfg.ClientID).
		SetUsername(cfg.Username).
		SetPassword(cfg.Password).
		SetTLSConfig(cfg.TLS).
		SetProtocolVersion(4).
		SetCleanSession(true).
		SetStore(paho.NewMemoryStore()).
		SetOrderMatters(true).
		SetAutoReconnect(false).
		SetConnectRetry(false).
		SetConnectTimeout(5 * time.Second).
		SetKeepAlive(15 * time.Second).
		SetPingTimeout(5 * time.Second).
		SetWriteTimeout(5 * time.Second).
		SetConnectionLostHandler(func(_ paho.Client, err error) { lost <- err })

	// A new client per session isolates its callbacks and MQTT packet IDs.
	client := paho.NewClient(opts)
	connect := client.Connect()
	defer client.Disconnect(250)
	if err := await(ctx, connect, nil); err != nil {
		return false, fmt.Errorf("connect: %w", err)
	}
	session := state.Begin()
	defer state.End(session)
	filter := cfg.Prefix + "/#"
	sub := client.Subscribe(filter, cfg.QoS, func(_ paho.Client, msg paho.Message) {
		state.Receive(session, msg.Topic(), msg.Payload(), msg.Retained(), time.Now())
	})
	if err := await(ctx, sub, lost); err != nil {
		return false, fmt.Errorf("subscribe: %w", err)
	}
	granted, ok := sub.(*paho.SubscribeToken).Result()[filter]
	if !ok || granted > 2 {
		return false, fmt.Errorf("broker rejected MQTT subscription")
	}
	if !client.IsConnectionOpen() {
		return false, fmt.Errorf("connection closed before subscription was ready")
	}
	state.Subscribed(session)
	log.Info("MQTT subscription established", "qos", granted)
	select {
	case <-ctx.Done():
		return true, ctx.Err()
	case err := <-lost:
		return true, err
	}
}

func await(ctx context.Context, token paho.Token, lost <-chan error) error {
	timer := time.NewTimer(7 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return context.DeadlineExceeded
	case err := <-lost:
		return err
	case <-token.Done():
		return token.Error()
	}
}
