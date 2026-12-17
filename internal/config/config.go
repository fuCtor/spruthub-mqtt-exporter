package config

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Config struct {
	URL, Username, Password, Prefix, ClientID, HTTPAddr string
	QoS                                                 byte
	TLS                                                 *tls.Config
	LogLevel                                            slog.Level
	Hidden                                              bool
	MaxCharacteristics, MaxPayload                      int
}

func Load() (Config, error) {
	var c Config
	c.URL, c.Username, c.Password = os.Getenv("MQTT_URL"), os.Getenv("MQTT_USERNAME"), os.Getenv("MQTT_PASSWORD")
	u, err := url.Parse(c.URL)
	if err != nil || u.Hostname() == "" || u.Port() == "" || u.User != nil || u.Path != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return c, fmt.Errorf("MQTT_URL must supply a broker host and port without credentials or path")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return c, fmt.Errorf("invalid port in MQTT_URL")
	}
	switch u.Scheme {
	case "tcp", "mqtt":
		u.Scheme = "tcp"
	case "tls", "ssl", "mqtts":
		u.Scheme = "tls"
	default:
		return c, fmt.Errorf("MQTT_URL must use tcp or tls")
	}
	c.URL = u.String()
	if file := os.Getenv("MQTT_PASSWORD_FILE"); file != "" {
		if c.Password != "" {
			return c, fmt.Errorf("set only one of MQTT_PASSWORD and MQTT_PASSWORD_FILE")
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return c, fmt.Errorf("cannot read MQTT_PASSWORD_FILE: %w", err)
		}
		c.Password = strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	}
	if c.Password != "" && c.Username == "" {
		return c, fmt.Errorf("MQTT_USERNAME is required when a password is set")
	}
	c.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	if file := os.Getenv("MQTT_TLS_CA_FILE"); file != "" {
		if u.Scheme != "tls" {
			return c, fmt.Errorf("MQTT_TLS_CA_FILE requires TLS")
		}
		roots, err := x509.SystemCertPool()
		if err != nil {
			return c, fmt.Errorf("load system CA certificates: %w", err)
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return c, fmt.Errorf("read MQTT_TLS_CA_FILE: %w", err)
		}
		if !roots.AppendCertsFromPEM(raw) {
			return c, fmt.Errorf("MQTT_TLS_CA_FILE has no valid PEM certificates")
		}
		c.TLS.RootCAs = roots
	}
	c.Prefix = setting("MQTT_TOPIC_PREFIX", "monitoring")
	if len(c.Prefix) > 1024 || !utf8.ValidString(c.Prefix) ||
		strings.ContainsAny(c.Prefix, "+#\x00") || strings.HasPrefix(c.Prefix, "$") {
		return c, fmt.Errorf("invalid MQTT_TOPIC_PREFIX")
	}
	for _, part := range strings.Split(c.Prefix, "/") {
		if part == "" {
			return c, fmt.Errorf("MQTT_TOPIC_PREFIX contains an empty topic level")
		}
	}
	c.ClientID = setting("MQTT_CLIENT_ID", "spruthub-exporter")
	c.HTTPAddr = setting("HTTP_LISTEN_ADDR", ":9101")
	qos, err := integer("MQTT_QOS", "1", 0, 2)
	if err != nil {
		return c, err
	}
	c.QoS = byte(qos)
	c.MaxCharacteristics, err = integer("MAX_CHARACTERISTICS", "10000", 1, 1000000)
	if err != nil {
		return c, err
	}
	c.MaxPayload, err = integer("MAX_PAYLOAD_BYTES", "65536", 1, 32<<20)
	if err != nil {
		return c, err
	}
	c.Hidden, err = strconv.ParseBool(setting("EXPORT_HIDDEN_CHARACTERISTICS", "false"))
	if err != nil {
		return c, fmt.Errorf("invalid EXPORT_HIDDEN_CHARACTERISTICS")
	}
	if err := c.LogLevel.UnmarshalText([]byte(setting("LOG_LEVEL", "info"))); err != nil {
		return c, fmt.Errorf("invalid LOG_LEVEL")
	}
	return c, nil
}

func setting(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func integer(name, fallback string, min, max int) (int, error) {
	value, err := strconv.Atoi(setting(name, fallback))
	if err != nil || value < min || value > max {
		return 0, fmt.Errorf("%s must be an integer from %d to %d", name, min, max)
	}
	return value, nil
}
