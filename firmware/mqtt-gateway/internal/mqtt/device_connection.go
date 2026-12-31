package mqtt

import (
	"context"
	"log"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/config"
	"github.com/eclipse/paho.golang/autopaho"
)

const disconnectTimeout = 5 * time.Second

type DeviceConnection struct {
	manager *autopaho.ConnectionManager
	up      atomic.Bool
}

func ConnectDevice(settings config.Settings, onError ErrorHandler, statusTopic string) *DeviceConnection {
	connection := &DeviceConnection{}
	connection.manager = connectBroker(brokerConfig(settings, onError, brokerSession{
		clientID:    deviceClientID(settings, statusTopic),
		statusTopic: statusTopic,
		onUp:        func(*autopaho.ConnectionManager) { connection.up.Store(true) },
		onDown:      func() { connection.up.Store(false) },
	}))
	return connection
}

func deviceClientID(settings config.Settings, statusTopic string) string {
	return clientIDPrefix + settings.GatewayName + "-" + strings.ReplaceAll(statusTopic, "/", "-")
}

func (c *DeviceConnection) Connected() bool {
	return c.up.Load()
}

func (c *DeviceConnection) Disconnect() {
	ctx, cancel := context.WithTimeout(context.Background(), disconnectTimeout)
	defer cancel()
	if err := c.manager.Disconnect(ctx); err != nil {
		log.Printf("mqtt disconnect: %v", err)
	}
}
