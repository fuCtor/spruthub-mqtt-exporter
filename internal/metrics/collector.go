package metrics

import (
	"strings"

	"github.com/prometheus/client_golang/prometheus"

	"spruthub-exporter/internal/model"
)

var labelNames = []string{
	"accessory_id", "service_id", "characteristic_id", "accessory_name",
	"service_type", "service_name", "characteristic_type", "room",
}

type diagnostic struct {
	desc  *prometheus.Desc
	kind  prometheus.ValueType
	value func(model.Snapshot) float64
}

type Collector struct {
	state       *model.Model
	diagnostics []diagnostic
	descs       map[string]*prometheus.Desc
}

func New(state *model.Model) *Collector {
	c := &Collector{state: state, descs: make(map[string]*prometheus.Desc)}
	for name, help := range map[string]string{
		"temperature_celsius":                   "Current temperature in degrees Celsius.",
		"humidity_percent":                      "Current relative humidity in percent.",
		"heater_cooler_state":                   "Current heater/cooler state code.",
		"target_heater_cooler_state":            "Target heater/cooler state code.",
		"heating_threshold_temperature_celsius": "Heating threshold in degrees Celsius.",
		"cooling_threshold_temperature_celsius": "Cooling threshold in degrees Celsius.",
		"rotation_speed_level":                  "Sprut.Hub rotation speed setting without a reported unit.",
		"device_online":                         "Last online flag reported by Sprut.Hub, including retained flags.",
	} {
		c.descs[name] = prometheus.NewDesc("spruthub_"+name, help, labelNames, nil)
	}
	c.descs["characteristic_value"] = prometheus.NewDesc(
		"spruthub_characteristic_value", "Numeric value of a Sprut.Hub characteristic in the reported unit.",
		append(append([]string(nil), labelNames...), "unit"), nil)
	add := func(name, help string, kind prometheus.ValueType, value func(model.Snapshot) float64) {
		c.diagnostics = append(c.diagnostics, diagnostic{
			prometheus.NewDesc("spruthub_exporter_"+name, help, nil, nil), kind, value,
		})
	}
	gauge := prometheus.GaugeValue
	counter := prometheus.CounterValue
	add("mqtt_connected", "Whether the exporter has an MQTT connection.", gauge, func(s model.Snapshot) float64 { return flag(s.Connected) })
	add("mqtt_subscribed", "Whether the broker acknowledged the current MQTT subscription.", gauge, func(s model.Snapshot) float64 { return flag(s.Subscribed) })
	add("mqtt_messages_total", "Number of received MQTT messages.", counter, func(s model.Snapshot) float64 { return float64(s.Messages) })
	add("mqtt_reconnects_total", "Number of successful MQTT reconnections.", counter, func(s model.Snapshot) float64 { return float64(s.Reconnects) })
	add("accessories", "Number of accessories in the current MQTT session.", gauge, func(s model.Snapshot) float64 { return float64(s.Accessories) })
	add("services", "Number of services in the current MQTT session.", gauge, func(s model.Snapshot) float64 { return float64(s.Services) })
	add("characteristics", "Number of characteristics in the current MQTT session.", gauge, func(s model.Snapshot) float64 { return float64(s.Characteristics) })
	add("exported_characteristics", "Number of characteristics exported in this scrape.", gauge, func(s model.Snapshot) float64 { return float64(len(s.Readings)) })
	add("parse_errors_total", "Number of invalid MQTT topics, payloads or supported values.", counter, func(s model.Snapshot) float64 { return float64(s.ParseErrors) })
	add("dropped_messages_total", "Number of MQTT updates rejected by exporter limits.", counter, func(s model.Snapshot) float64 { return float64(s.Dropped) })
	add("last_message_timestamp_seconds", "Unix time of the last received MQTT message, or zero before the first.", gauge, func(s model.Snapshot) float64 {
		if s.LastMessage.IsZero() {
			return 0
		}
		return float64(s.LastMessage.Unix())
	})
	return c
}

func flag(value bool) float64 {
	if value {
		return 1
	}
	return 0
}

func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range c.diagnostics {
		ch <- d.desc
	}
	for _, d := range c.descs {
		ch <- d
	}
}

func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	snapshot := c.state.Snapshot()
	for _, d := range c.diagnostics {
		ch <- prometheus.MustNewConstMetric(d.desc, d.kind, d.value(snapshot))
	}
	for _, r := range snapshot.Readings {
		family := metricFamily(r)
		labels := []string{r.AccessoryID, r.ServiceID, r.CharacteristicID, r.AccessoryName,
			r.ServiceType, r.ServiceName, r.CharacteristicType, r.Room}
		if family == "characteristic_value" {
			labels = append(labels, r.Unit)
		}
		ch <- prometheus.MustNewConstMetric(c.descs[family], prometheus.GaugeValue, r.Number, labels...)
	}
}

func metricFamily(r model.Reading) string {
	unit := strings.ToLower(strings.TrimSpace(r.Unit))
	celsius := unit == "" || unit == "°c" || unit == "celsius"
	switch r.CharacteristicType {
	case "CurrentTemperature":
		if celsius {
			return "temperature_celsius"
		}
	case "HeatingThresholdTemperature":
		if celsius {
			return "heating_threshold_temperature_celsius"
		}
	case "CoolingThresholdTemperature":
		if celsius {
			return "cooling_threshold_temperature_celsius"
		}
	case "CurrentRelativeHumidity":
		if (unit == "" || unit == "%" || unit == "percentage" || unit == "percent") && r.Number >= 0 && r.Number <= 100 {
			return "humidity_percent"
		}
	case "CurrentHeaterCoolerState":
		if unit == "" {
			return "heater_cooler_state"
		}
	case "TargetHeaterCoolerState":
		if unit == "" {
			return "target_heater_cooler_state"
		}
	case "RotationSpeed":
		// The observed HeaterCooler reports a unitless setting. A percent
		// or RPM characteristic keeps its own unit via the generic metric.
		if unit == "" && r.ServiceType == "HeaterCooler" {
			return "rotation_speed_level"
		}
	case "C_Online":
		if unit == "" && (r.Format == "bool" || r.Format == "boolean") {
			return "device_online"
		}
	}
	return "characteristic_value"
}
