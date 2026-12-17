package model

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

type topic struct {
	accessory, service, characteristic, property string
}

func parseTopic(prefix, path string) (topic, bool) {
	if path == prefix {
		return topic{}, true
	}
	suffix, ok := strings.CutPrefix(path, prefix+"/accessories/")
	if !ok || len(suffix) > 160 {
		return topic{}, false
	}
	parts := strings.Split(suffix, "/")
	if len(parts) > 4 {
		return topic{}, false
	}
	var t topic
	fields := []*string{&t.accessory, &t.service, &t.characteristic, &t.property}
	for i, part := range parts {
		if part == "" {
			return topic{}, false
		}
		if i < 3 {
			if _, err := strconv.ParseUint(part, 10, 64); err != nil || len(part) > 20 {
				return topic{}, false
			}
		}
		*fields[i] = part
	}
	return t, true
}

func decodeText(raw string) string {
	s := strings.TrimSpace(raw)
	var decoded string
	if strings.HasPrefix(s, `"`) && json.Unmarshal([]byte(s), &decoded) == nil {
		return decoded
	}
	return s
}

func boolean(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1":
		return true, true
	case "false", "0":
		return false, true
	default:
		return false, false
	}
}

func number(format, raw string) (float64, bool) {
	raw = strings.TrimSpace(raw)
	switch format {
	case "bool", "boolean":
		value, ok := boolean(raw)
		if value {
			return 1, ok
		}
		return 0, ok
	case "float", "float32", "float64", "double":
		if strings.ContainsAny(raw, "xXpP_") {
			return 0, false
		}
		bits := 64
		if format == "float32" {
			bits = 32
		}
		value, err := strconv.ParseFloat(raw, bits)
		return value, err == nil && !math.IsNaN(value) && !math.IsInf(value, 0)
	case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64":
		unsigned := strings.HasPrefix(format, "u")
		width := strings.TrimPrefix(strings.TrimPrefix(format, "u"), "int")
		bits := 64
		if width != "" {
			bits, _ = strconv.Atoi(width)
		}
		if unsigned {
			value, err := strconv.ParseUint(raw, 10, bits)
			return float64(value), err == nil
		}
		value, err := strconv.ParseInt(raw, 10, bits)
		return float64(value), err == nil
	default:
		return 0, false
	}
}

func numericFormat(format string) bool {
	switch format {
	case "bool", "boolean", "float", "float32", "float64", "double",
		"int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64":
		return true
	default:
		return false
	}
}

func knownProperty(key string) bool {
	switch key {
	case "", "type", "format", "unit", "read", "write", "events", "hidden", "minValue", "maxValue",
		"minStep", "maxLen", "validValues", "timedWrite", "writeResponse", "additionalAuthorization":
		return true
	default:
		return false
	}
}
