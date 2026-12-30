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

type connection interface {
	connected() bool
	disconnect()
}

type aliveDevice struct {
	connection connection
	lastSeen   time.Time
}

type Heartbeats struct {
	connect func(statusTopic string) connection

	mutex   sync.Mutex
	devices map[string]*aliveDevice
}

func newHeartbeats(connect func(statusTopic string) connection) *Heartbeats {
	return &Heartbeats{connect: connect, devices: map[string]*aliveDevice{}}
}

func (h *Heartbeats) run(ticks <-chan time.Time) {
	for now := range ticks {
		h.disconnectSilent(now)
	}
}

func (h *Heartbeats) refresh(statusTopic string, now time.Time) {
	h.mutex.Lock()
	defer h.mutex.Unlock()
	if device, found := h.devices[statusTopic]; found {
		device.lastSeen = now
		return
	}
	h.devices[statusTopic] = &aliveDevice{connection: h.connect(statusTopic), lastSeen: now}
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
