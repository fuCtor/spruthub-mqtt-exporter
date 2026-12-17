package model

import (
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const maxCacheBytes = 32 << 20

type accessory struct {
	topicName string
	services  map[string]*service
}

type service struct {
	typ   string
	chars map[string]*characteristic
}

type characteristic struct {
	value          *string
	properties     map[string]string
	lastReceivedAt time.Time
	retained       bool
	number         float64
	numeric        bool
}

type Reading struct {
	AccessoryID, ServiceID, CharacteristicID string
	AccessoryName, ServiceType, ServiceName  string
	CharacteristicType, Room, Unit, Format   string
	Number                                   float64
}

type Snapshot struct {
	Connected, Subscribed                      bool
	Accessories, Services, Characteristics     int
	Messages, Reconnects, ParseErrors, Dropped uint64
	LastMessage                                time.Time
	Readings                                   []Reading
}

type Model struct {
	mu                     sync.RWMutex
	prefix                 string
	maxObjects, maxPayload int
	includeHidden          bool
	session                uint64
	state                  Snapshot
	cache                  map[string]*accessory
	cacheBytes             int
}

func New(prefix string, maxObjects, maxPayload int, includeHidden bool) *Model {
	return &Model{prefix: prefix, maxObjects: maxObjects, maxPayload: maxPayload, includeHidden: includeHidden}
}

func (m *Model) Begin() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session > 0 {
		m.state.Reconnects++
	}
	m.session++
	m.cache = make(map[string]*accessory)
	m.state.Connected = true
	m.state.Subscribed = false
	m.state.Accessories, m.state.Services, m.state.Characteristics, m.cacheBytes = 0, 0, 0, 0
	return m.session
}

func (m *Model) End(session uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session == session {
		m.cache = nil
		m.state.Connected, m.state.Subscribed = false, false
		m.state.Accessories, m.state.Services, m.state.Characteristics, m.cacheBytes = 0, 0, 0, 0
	}
}

func (m *Model) Subscribed(session uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session == session && m.state.Connected {
		m.state.Subscribed = true
	}
}

func (m *Model) Ready() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state.Subscribed
}

func (m *Model) Receive(session uint64, path string, payload []byte, retained bool, received time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session != session || !m.state.Connected {
		return
	}
	m.state.Messages++
	m.state.LastMessage = received
	if len(payload) > m.maxPayload {
		m.state.Dropped++
		return
	}
	t, ok := parseTopic(m.prefix, path)
	if !ok || !utf8.Valid(payload) {
		m.state.ParseErrors++
		return
	}
	if t.accessory == "" || !knownProperty(t.property) {
		return
	}
	deleting := len(payload) == 0
	value := decodeText(string(payload))
	switch t.property {
	case "read", "write", "events", "hidden", "timedWrite", "writeResponse", "additionalAuthorization":
		if _, ok := boolean(value); !ok && !deleting {
			m.state.ParseErrors++
			if t.property == "hidden" {
				value = "true"
			} else {
				deleting = true
			}
		}
	case "format":
		value = strings.ToLower(strings.TrimSpace(value))
	}
	m.apply(t, value, deleting, retained, received)
}

func (m *Model) apply(t topic, value string, deleting, retained bool, received time.Time) {
	a := m.cache[t.accessory]
	var s *service
	var c *characteristic
	if a != nil {
		s = a.services[t.service]
	}
	if s != nil {
		c = s.chars[t.characteristic]
	}
	if deleting && (a == nil || t.service != "" && s == nil || t.characteristic != "" && c == nil) {
		return
	}
	var old string
	switch {
	case t.service == "" && a != nil:
		old = a.topicName
	case t.characteristic == "" && s != nil:
		old = s.typ
	case c != nil && t.property != "":
		old = c.properties[t.property]
	case c != nil && c.value != nil:
		old = *c.value
	}
	if deleting {
		value = ""
	}
	if m.cacheBytes+len(value)-len(old) > maxCacheBytes ||
		a == nil && m.state.Accessories >= m.maxObjects ||
		t.service != "" && s == nil && m.state.Services >= m.maxObjects ||
		t.characteristic != "" && c == nil && m.state.Characteristics >= m.maxObjects {
		m.state.Dropped++
		return
	}
	value = strings.Clone(value)
	m.cacheBytes += len(value) - len(old)
	if a == nil {
		a = &accessory{services: make(map[string]*service)}
		m.cache[t.accessory] = a
		m.state.Accessories++
	}
	if t.service == "" {
		a.topicName = value
		m.prune(t, a, nil, nil)
		return
	}
	if s == nil {
		s = &service{chars: make(map[string]*characteristic)}
		a.services[t.service] = s
		m.state.Services++
	}
	if t.characteristic == "" {
		s.typ = value
		m.prune(t, a, s, nil)
		return
	}
	if c == nil {
		c = &characteristic{properties: make(map[string]string)}
		s.chars[t.characteristic] = c
		m.state.Characteristics++
	}
	if t.property == "" {
		c.value = nil
		c.lastReceivedAt, c.retained = received, retained
		if !deleting {
			c.value = &value
		}
	} else if deleting {
		delete(c.properties, t.property)
	} else {
		c.properties[t.property] = value
	}
	if t.property == "" || t.property == "format" {
		c.numeric = false
		format := c.properties["format"]
		if c.value != nil && numericFormat(format) {
			c.number, c.numeric = number(format, *c.value)
			if !c.numeric {
				m.state.ParseErrors++
			}
		}
	}
	m.prune(t, a, s, c)
}

func (m *Model) prune(t topic, a *accessory, s *service, c *characteristic) {
	if c != nil && c.value == nil && len(c.properties) == 0 {
		delete(s.chars, t.characteristic)
		m.state.Characteristics--
	}
	if s != nil && s.typ == "" && len(s.chars) == 0 {
		delete(a.services, t.service)
		m.state.Services--
	}
	if a.topicName == "" && len(a.services) == 0 {
		delete(m.cache, t.accessory)
		m.state.Accessories--
	}
}

type metadata struct {
	name, room, manufacturer, model string
}

func (s *service) metadata() metadata {
	var result metadata
	ids := make(map[string]string, 4)
	for id, c := range s.chars {
		if c.value == nil || *c.value == "" {
			continue
		}
		typ := c.properties["type"]
		var field *string
		switch typ {
		case "Name":
			field = &result.name
		case "C_Room":
			field = &result.room
		case "Manufacturer":
			field = &result.manufacturer
		case "Model":
			field = &result.model
		default:
			continue
		}
		if ids[typ] == "" || id < ids[typ] {
			ids[typ], *field = id, *c.value
		}
	}
	return result
}

func (m *Model) Snapshot() Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := m.state
	if !out.Subscribed {
		return out
	}
	for aid, a := range m.cache {
		name, room := a.topicName, ""
		var infoID, roomID string
		services := make(map[string]metadata, len(a.services))
		for sid, s := range a.services {
			meta := s.metadata()
			services[sid] = meta
			if s.typ == "AccessoryInformation" && (infoID == "" || sid < infoID) {
				infoID = sid
			}
			if meta.room != "" && (roomID == "" || sid < roomID) {
				roomID = sid
			}
		}
		info := services[infoID]
		if info.name != "" {
			name = info.name
		}
		room = services[roomID].room
		if info.room != "" {
			room = info.room
		}
		for sid, s := range a.services {
			for cid, c := range s.chars {
				typ := c.properties["type"]
				read, _ := boolean(c.properties["read"])
				hidden, _ := boolean(c.properties["hidden"])
				if !c.numeric || !read || typ == "" || hidden && !m.includeHidden {
					continue
				}
				switch typ {
				case "Name", "C_Room", "SerialNumber", "Manufacturer", "Model":
					continue
				}
				out.Readings = append(out.Readings, Reading{
					AccessoryID: aid, ServiceID: sid, CharacteristicID: cid,
					AccessoryName: name, ServiceType: s.typ, ServiceName: services[sid].name,
					CharacteristicType: typ, Room: room, Unit: c.properties["unit"],
					Format: c.properties["format"], Number: c.number,
				})
			}
		}
	}
	return out
}
