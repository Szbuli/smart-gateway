package gateway

import (
	"strconv"
	"testing"
	"time"
)

type fakeConnection struct {
	down, disconnected bool
}

func (c *fakeConnection) Connected() bool {
	return !c.down
}

func (c *fakeConnection) Disconnect() {
	c.disconnected = true
}

func TestOnlySilentDevicesGoOffline(t *testing.T) {
	connections := map[string]*fakeConnection{}
	heartbeats := NewHeartbeats(func(topic string) Connection {
		connections[topic] = &fakeConnection{}
		return connections[topic]
	})
	start := time.Now()
	heartbeats.deviceSeen("silent", start)
	heartbeats.deviceSeen("active", start)
	heartbeats.deviceSeen("active", start.Add(time.Minute))

	ticks := make(chan time.Time, 1)
	ticks <- start.Add(71 * time.Second)
	close(ticks)
	heartbeats.Run(ticks)

	silent := connections["silent"]
	if !silent.disconnected || connections["active"].disconnected {
		t.Error("the wrong device went offline")
	}
	heartbeats.deviceSeen("silent", start.Add(80*time.Second))
	if connections["silent"] == silent {
		t.Error("the device did not get a new connection")
	}
}

func TestSilentDeviceWaitsForTheBroker(t *testing.T) {
	device := &fakeConnection{down: true}
	heartbeats := NewHeartbeats(func(string) Connection { return device })
	start := time.Now()
	heartbeats.deviceSeen("silent", start)

	heartbeats.disconnectSilent(start.Add(71 * time.Second))
	if device.disconnected {
		t.Error("the broker was not told that the device is offline")
	}
	device.down = false
	heartbeats.disconnectSilent(start.Add(86 * time.Second))
	if !device.disconnected {
		t.Error("the device did not go offline")
	}
}

func TestDevicesCanAppearDuringTheCheck(t *testing.T) {
	heartbeats := NewHeartbeats(func(string) Connection { return &fakeConnection{} })
	start := time.Now()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 5000 {
			heartbeats.deviceSeen(strconv.Itoa(i), start)
		}
	}()
	for {
		select {
		case <-done:
			return
		default:
			heartbeats.disconnectSilent(start)
		}
	}
}
