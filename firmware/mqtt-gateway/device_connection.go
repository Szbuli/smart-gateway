package main

import (
	"context"
	"log"
	"strings"
	"sync/atomic"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
)

const disconnectTimeout = 5 * time.Second

type DeviceConnection struct {
	manager *autopaho.ConnectionManager
	up      atomic.Bool
}

func connectDevice(settings Settings, stats *Stats, statusTopic string) Connection {
	connection := &DeviceConnection{}
	connection.manager = connectBroker(brokerConfig(settings, stats, Session{
		clientID:    deviceClientID(settings, statusTopic),
		statusTopic: statusTopic,
		onUp:        func(*autopaho.ConnectionManager) { connection.up.Store(true) },
		onDown:      func() { connection.up.Store(false) },
	}))
	return connection
}

func deviceClientID(settings Settings, statusTopic string) string {
	return clientIDPrefix + settings.gatewayName + "-" + strings.ReplaceAll(statusTopic, "/", "-")
}

func (c *DeviceConnection) connected() bool {
	return c.up.Load()
}

func (c *DeviceConnection) disconnect() {
	ctx, cancel := context.WithTimeout(context.Background(), disconnectTimeout)
	defer cancel()
	if err := c.manager.Disconnect(ctx); err != nil {
		log.Printf("mqtt disconnect: %v", err)
	}
}
