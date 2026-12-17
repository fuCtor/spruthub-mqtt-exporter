package config

import (
	"crypto/tls"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadTLSAndPasswordFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(file, []byte("pass with trailing space \r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"MQTT_URL": "mqtts://mqtt.example:8873", "MQTT_USERNAME": "reader",
		"MQTT_PASSWORD": "", "MQTT_PASSWORD_FILE": file, "MQTT_TLS_CA_FILE": "",
		"MQTT_QOS": "", "MQTT_TOPIC_PREFIX": "",
	} {
		t.Setenv(name, value)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.URL != "tls://mqtt.example:8873" || cfg.Password != "pass with trailing space " ||
		cfg.TLS.MinVersion != tls.VersionTLS12 || cfg.TLS.InsecureSkipVerify ||
		cfg.Prefix != "monitoring" || cfg.QoS != 1 {
		t.Fatal("unexpected configuration")
	}
	t.Setenv("MQTT_PASSWORD", "conflict")
	if _, err := Load(); err == nil {
		t.Fatal("accepted both password sources")
	}
	t.Setenv("MQTT_URL", "tcp://user:secret@example.net:1883")
	if _, err := Load(); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("invalid MQTT URL was accepted or error exposed credentials")
	}
}
