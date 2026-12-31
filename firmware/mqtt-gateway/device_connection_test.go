package main

import (
	"testing"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
)

func TestDeviceConnectionReportsAvailability(t *testing.T) {
	b := startBroker(t, new(auth.AllowHook))
	device := connectDevice(b.settings, &Stats{}, "device/status")
	b.waitFor(t, "device/status", online)
	for !device.connected() {
		time.Sleep(time.Millisecond)
	}
	b.dropConnections()
	b.waitFor(t, "device/status", offline)
	b.waitFor(t, "device/status", online)
	device.disconnect()
	b.waitFor(t, "device/status", offline)
}

func TestRestartedGatewayReplacesItsOldConnection(t *testing.T) {
	b := startBroker(t, new(auth.AllowHook))
	connectDevice(b.settings, &Stats{}, "device/status")
	b.waitFor(t, "device/status", online)
	first := brokerConfig(b.settings, &Stats{}, Session{
		clientID:    deviceClientID(b.settings, "device/status"),
		statusTopic: "device/status",
		onUp:        func(*autopaho.ConnectionManager) {},
	})
	first.OnConnectionDown = func() bool { return false }
	connectBroker(first)
	b.waitFor(t, "device/status", offline)
	b.waitFor(t, "device/status", online)
}
