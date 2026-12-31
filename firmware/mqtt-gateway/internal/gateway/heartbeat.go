package gateway

import (
	"log"
	"sync"
	"time"
)

const (
	maxSilence        = 70 * time.Second
	HeartbeatInterval = 15 * time.Second
)

type Connection interface {
	Connected() bool
	Disconnect()
}

type aliveDevice struct {
	connection Connection
	lastSeen   time.Time
}

type Heartbeats struct {
	connect func(statusTopic string) Connection

	mutex   sync.Mutex
	devices map[string]*aliveDevice
}

func NewHeartbeats(connect func(statusTopic string) Connection) *Heartbeats {
	return &Heartbeats{connect: connect, devices: map[string]*aliveDevice{}}
}

func (h *Heartbeats) Run(ticks <-chan time.Time) {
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
	h.devices[statusTopic] = &aliveDevice{connection: h.connect(statusTopic), lastSeen: now}
}

func (h *Heartbeats) disconnectSilent(now time.Time) {
	h.mutex.Lock()
	defer h.mutex.Unlock()
	for topic, device := range h.devices {
		if now.Sub(device.lastSeen) > maxSilence && device.connection.Connected() {
			log.Printf("%s: no heartbeat", topic)
			delete(h.devices, topic)
			device.connection.Disconnect()
		}
	}
}
