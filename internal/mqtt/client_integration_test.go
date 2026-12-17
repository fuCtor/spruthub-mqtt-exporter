package mqtt_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
	"github.com/prometheus/client_golang/prometheus"

	"spruthub-exporter/internal/config"
	"spruthub-exporter/internal/httpserver"
	"spruthub-exporter/internal/metrics"
	"spruthub-exporter/internal/model"
	"spruthub-exporter/internal/mqtt"
)

func TestMosquittoReconnect(t *testing.T) {
	if os.Getenv("SPRUTHUB_TEST_DOCKER") != "1" {
		t.Skip("set SPRUTHUB_TEST_DOCKER=1 to run against an isolated Mosquitto container")
	}
	docker := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("docker %v: %v\nstdout: %s\nstderr: %s", args, err, out, stderr.String())
		}
		return strings.TrimSpace(string(out))
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	id := docker("run", "-d", "--publish", address+":1883", "--entrypoint", "sh", "eclipse-mosquitto:latest", "-ec",
		"printf 'listener 1883\nallow_anonymous true\npersistence true\npersistence_location /tmp/\n' >/tmp/spruthub.conf; exec mosquitto -c /tmp/spruthub.conf")
	t.Cleanup(func() { docker("rm", "-f", id) })
	if published := docker("port", id, "1883/tcp"); published != address {
		t.Fatalf("unexpected local broker address: %s", published)
	}
	cfg := config.Config{URL: "tcp://" + address, Prefix: "monitoring", ClientID: "exporter-test", QoS: 1}
	var publisher paho.Client
	waitFor(t, func() bool {
		publisher = paho.NewClient(paho.NewClientOptions().AddBroker(cfg.URL).
			SetClientID("fixture-writer").SetAutoReconnect(false).SetConnectTimeout(time.Second))
		token := publisher.Connect()
		return token.WaitTimeout(2*time.Second) && token.Error() == nil
	})
	publish := func(path, value string, retain bool) {
		t.Helper()
		token := publisher.Publish("monitoring/accessories/"+path, 1, retain, value)
		if !token.WaitTimeout(2*time.Second) || token.Error() != nil {
			t.Fatalf("publish fixture %s: %v", path, token.Error())
		}
	}
	publish("34/28/30", "-3", true)
	for _, id := range []string{"30", "31"} {
		publish("34/28/"+id+"/format", "float", true)
		publish("34/28/"+id+"/type", "CurrentTemperature", true)
		publish("34/28/"+id+"/read", "true", true)
	}

	state := model.New("monitoring", 100, 1024, false)
	registry := prometheus.NewRegistry()
	registry.MustRegister(metrics.New(state))
	server := httptest.NewServer(httpserver.New(":0", state, registry).Handler)
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		mqtt.Run(ctx, cfg, state, slog.New(slog.DiscardHandler))
	}()
	defer func() { cancel(); <-done }()
	get := func(path string) (int, string) {
		t.Helper()
		response, err := server.Client().Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, string(body)
	}
	hasReading := func(id, value string) bool {
		_, body := get("/metrics")
		for _, line := range strings.Split(body, "\n") {
			if strings.Contains(line, fmt.Sprintf(`characteristic_id="%s"`, id)) && strings.HasSuffix(line, " "+value) {
				return true
			}
		}
		return false
	}
	waitFor(t, func() bool { return state.Ready() && hasReading("30", "-3") })
	publish("34/28/31", "27", false)
	waitFor(t, func() bool { return hasReading("31", "27") })
	// A live MQTT 3.1.1 notification of a retained deletion clears one field.
	publish("34/28/30", "", true)
	waitFor(t, func() bool { return !hasReading("30", "-3") })
	publish("34/28/30", "-2", true)
	waitFor(t, func() bool { return hasReading("30", "-2") })
	publisher.Disconnect(250)
	docker("stop", "-t", "3", id)
	waitFor(t, func() bool {
		status, _ := get("/readyz")
		_, body := get("/metrics")
		return status == 503 && strings.Contains(body, "spruthub_exporter_mqtt_connected 0") &&
			!strings.Contains(body, "spruthub_temperature_celsius")
	})
	docker("start", id)
	waitFor(t, func() bool {
		return state.Snapshot().Reconnects >= 1 && state.Ready() && hasReading("30", "-2")
	})
	if hasReading("31", "27") {
		t.Fatal("non-retained reading survived the reconnect")
	}
}

func waitFor(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("expected condition was not reached")
}
