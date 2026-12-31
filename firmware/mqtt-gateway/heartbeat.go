package main

import (
	"log"
	"sync"
	"time"
)

const (
	maxSilence        = 70 * time.Second
	heartbeatInterval = 15 * time.Second
)

type Connection interface {
	connected() bool
	disconnect()
}

type connectFunc func(statusTopic string) Connection

type AliveDevice struct {
	connection Connection
	lastSeen   time.Time
}

type Heartbeats struct {
	connect connectFunc

	mutex   sync.Mutex
	devices map[string]*AliveDevice
}

func newHeartbeats(connect connectFunc) *Heartbeats {
	return &Heartbeats{connect: connect, devices: map[string]*AliveDevice{}}
}

func (h *Heartbeats) run(ticks <-chan time.Time) {
	for now := range ticks {
		h.disconnectSilent(now)
	}
}

func (h *Heartbeats) deviceSeen(statusTopic string, now time.Time) {
	h.mutex.Lock()
	defer h.mutex.Unlock()
	if device, found := h.devices[statusTopic]; found {
		device.lastSeen = now
		return
	}
	h.devices[statusTopic] = &AliveDevice{connection: h.connect(statusTopic), lastSeen: now}
}

func (h *Heartbeats) disconnectSilent(now time.Time) {
	h.mutex.Lock()
	defer h.mutex.Unlock()
	for topic, device := range h.devices {
		if now.Sub(device.lastSeen) > maxSilence && device.connection.connected() {
			log.Printf("%s: no heartbeat", topic)
			delete(h.devices, topic)
			device.connection.disconnect()
		}
	}
}
