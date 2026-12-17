package model

import (
	"fmt"
	"testing"
	"time"
)

func TestTopic(t *testing.T) {
	for _, path := range []string{"monitoring", "monitoring/accessories/42", "monitoring/accessories/42/16", "monitoring/accessories/42/16/18", "monitoring/accessories/42/16/18/format"} {
		if _, ok := parseTopic("monitoring", path); !ok {
			t.Errorf("rejected %s", path)
		}
	}
	for _, path := range []string{"other/accessories/42", "monitoring/accessories/", "monitoring/accessories/42/abc", "monitoring/accessories/42/16/18/", "monitoring/accessories/42/16/18/type/x"} {
		if _, ok := parseTopic("monitoring", path); ok {
			t.Errorf("accepted %s", path)
		}
	}
}

func TestSnapshot(t *testing.T) {
	for _, metaFirst := range []bool{false, true} {
		t.Run(fmt.Sprint(metaFirst), func(t *testing.T) {
			m := New("monitoring", 100, 256, false)
			session := m.Begin()
			m.Subscribed(session)
			put := func(path, value string) {
				m.Receive(session, "monitoring/accessories/"+path, []byte(value), true, time.Unix(42, 0))
			}
			meta := func(path, typ, format string) {
				put(path+"/type", typ)
				put(path+"/format", format)
				put(path+"/read", "true")
			}
			p := "34/28/30"
			if metaFirst {
				meta(p, "CurrentTemperature", "float")
			}
			put(p, "-3")
			if !metaFirst {
				if len(m.Snapshot().Readings) != 0 {
					t.Fatal("reading without metadata")
				}
				meta(p, "CurrentTemperature", "float")
			}
			put(p, "-3")
			put(p+"/write", "true")
			put("34", "Bridge name")
			put("34/1", "AccessoryInformation")
			meta("34/1/2", "Name", "string")
			meta("34/1/3", "C_Room", "string")
			put("34/1/2", `"Breezer"`)
			put("34/1/3", "Детская")
			s := m.Snapshot()
			if len(s.Readings) != 1 || s.Readings[0].Number != -3 || s.Readings[0].AccessoryName != "Breezer" || s.Readings[0].Room != "Детская" {
				t.Fatalf("unexpected snapshot: %+v", s)
			}
			put("34/1/3", "Спальня")
			put(p+"/unit", "°C")
			put(p+"/unit", "")
			if r := m.Snapshot().Readings[0]; r.Room != "Спальня" || r.Unit != "" || r.ServiceName != "" {
				t.Fatalf("unexpected reading: %+v", r)
			}
			put(p, "")
			if s := m.Snapshot(); len(s.Readings) != 0 || s.Characteristics != 3 {
				t.Fatalf("tombstone removed sibling metadata: %+v", s)
			}
			put(p, "invalid")
			if s := m.Snapshot(); len(s.Readings) != 0 || s.ParseErrors != 1 {
				t.Fatalf("invalid value: %+v", s)
			}
			put(p, "-1")
			m.End(session)
			if s := m.Snapshot(); len(s.Readings) != 0 || s.Connected {
				t.Fatalf("disconnected snapshot: %+v", s)
			}
			next := m.Begin()
			m.Subscribed(next)
			put(p, "-3") // Callback from the old session.
			m.Receive(next, "monitoring/accessories/"+p+"/format", []byte("float"), true, time.Now())
			if s := m.Snapshot(); len(s.Readings) != 0 || s.Reconnects != 1 {
				t.Fatalf("reconnected snapshot: %+v", s)
			}
		})
	}
}

func TestReadingsAndLimits(t *testing.T) {
	m := New("monitoring", 7, 64, false)
	session := m.Begin()
	m.Subscribed(session)
	put := func(path, value string) {
		m.Receive(session, "monitoring/accessories/"+path, []byte(value), false, time.Now())
	}
	for _, c := range []struct{ path, typ, format, value string }{
		{"34/13/1", "CustomBool", "bool", "true"},
		{"34/13/2", "CustomBool", "bool", "false"},
		{"34/13/3", "CustomEnum", "uint8", "2"},
		{"34/13/4", "SerialNumber", "string", "01234"},
		{"34/13/5", "CustomFloat", "float", "1.5"},
		{"34/28/6", "CustomFloat", "float", `"2.5"`},
		{"42/1/1", "CustomInt", "int", "-2"},
		{"42/1/2", "TooMany", "uint", "9"},
	} {
		put(c.path+"/type", c.typ)
		put(c.path+"/format", c.format)
		put(c.path+"/read", "true")
		put(c.path, c.value)
	}
	put("42/1/1", string(make([]byte, 65)))
	put("invalid", "1")
	s := m.Snapshot()
	if len(s.Readings) != 6 || s.Accessories != 2 || s.Characteristics != 7 || s.Dropped != 5 || s.ParseErrors != 1 {
		t.Fatalf("unexpected snapshot: %+v", s)
	}
	values := map[string]float64{}
	for _, r := range s.Readings {
		values[r.AccessoryID+"/"+r.ServiceID+"/"+r.CharacteristicID] = r.Number
	}
	for path, want := range map[string]float64{
		"34/13/1": 1, "34/13/2": 0, "34/13/3": 2, "34/13/5": 1.5, "34/28/6": 2.5, "42/1/1": -2,
	} {
		if got, ok := values[path]; !ok || got != want {
			t.Errorf("%s: got %v (present %v), want %v", path, got, ok, want)
		}
	}
}

func TestNumbers(t *testing.T) {
	for _, c := range []struct{ format, raw string }{
		{"float", "NaN"}, {"double", "+Inf"}, {"uint8", "256"}, {"int8", "-129"},
		{"uint16", "-1"}, {"int", "1.2"}, {"bool", "2"}, {"float", "0x1p0"},
	} {
		if _, ok := number(c.format, c.raw); ok {
			t.Errorf("accepted %s %s", c.format, c.raw)
		}
	}
}
