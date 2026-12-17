package httpserver_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
	prommodel "github.com/prometheus/common/model"

	"spruthub-exporter/internal/httpserver"
	"spruthub-exporter/internal/metrics"
	"spruthub-exporter/internal/model"
)

func TestHTTPAndConcurrentScrape(t *testing.T) {
	state := model.New("monitoring", 100, 1024, false)
	registry := prometheus.NewPedanticRegistry()
	registry.MustRegister(metrics.New(state))
	handler := httpserver.New(":0", state, registry).Handler
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	if get("/readyz").Code != 503 || get("/healthz").Code != 200 {
		t.Fatal("invalid health and readiness before connecting")
	}
	session := state.Begin()
	if get("/readyz").Code != 503 {
		t.Fatal("ready before SUBACK")
	}
	state.Subscribed(session)
	put := func(path, payload string) {
		state.Receive(session, "monitoring/accessories/"+path, []byte(payload), true, time.Now())
	}
	for i, unit := range []string{"°C", "", "°F", "°C"} {
		p := fmt.Sprintf("34/%d/30", i+1)
		put(p, "-3")
		put(p+"/type", "CurrentTemperature")
		put(p+"/read", "true")
		put(p+"/format", "float")
		if unit != "" {
			put(p+"/unit", unit)
		}
	}
	put("34/4/30/hidden", "true")
	if get("/readyz").Code != 200 {
		t.Fatal("not ready after SUBACK")
	}
	var updates sync.WaitGroup
	updates.Go(func() {
		for i := 0; i < 80; i++ {
			put("34/1/30", fmt.Sprint(i))
		}
	})
	for range 40 {
		response := get("/metrics")
		if response.Code != 200 {
			t.Fatalf("scrape failed: %s", response.Body.String())
		}
		parser := expfmt.NewTextParser(prommodel.UTF8Validation)
		families, err := parser.TextToMetricFamilies(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		temps := families["spruthub_temperature_celsius"].GetMetric()
		generic := families["spruthub_characteristic_value"].GetMetric()
		if len(temps) != 2 || len(generic) != 1 || len(temps[0].Label) != 8 || len(generic[0].Label) != 9 {
			t.Fatalf("unexpected families: named=%v generic=%v", temps, generic)
		}
	}
	updates.Wait()
	state.End(session)
	if get("/readyz").Code != 503 || strings.Contains(get("/metrics").Body.String(), "spruthub_temperature_celsius") {
		t.Fatal("device metrics after losing the connection")
	}
}
