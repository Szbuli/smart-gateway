package mqtt

import (
	"testing"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
)

func TestDeviceConnectionReportsAvailability(t *testing.T) {
	b := startBroker(t, new(auth.AllowHook))
	device := ConnectDevice(b.settings, ignoreError, "device/status")
	b.waitFor(t, "device/status", Online)
	for !device.Connected() {
		time.Sleep(time.Millisecond)
	}
	b.dropConnections()
	b.waitFor(t, "device/status", Offline)
	b.waitFor(t, "device/status", Online)
	device.Disconnect()
	b.waitFor(t, "device/status", Offline)
}

func TestRestartedGatewayReplacesItsOldConnection(t *testing.T) {
	b := startBroker(t, new(auth.AllowHook))
	ConnectDevice(b.settings, ignoreError, "device/status")
	b.waitFor(t, "device/status", Online)
	first := brokerConfig(b.settings, ignoreError, brokerSession{
		clientID:    deviceClientID(b.settings, "device/status"),
		statusTopic: "device/status",
		onUp:        func(*autopaho.ConnectionManager) {},
	})
	first.OnConnectionDown = func() bool { return false }
	connectBroker(first)
	b.waitFor(t, "device/status", Offline)
	b.waitFor(t, "device/status", Online)
}
