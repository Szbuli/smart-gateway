package main

import (
	_ "embed"
	"flag"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/can"
	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/config"
	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/gateway"
	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/mqtt"
	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/routing"
)

//go:embed VERSION
var versionFile string

const (
	canInterface      = "can0"
	canQueueSize      = 100
	canReconnectDelay = 5 * time.Second
	canRetryInterval  = 5 * time.Second
)

func main() {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	if err := run(os.Args[1:], signals); err != nil {
		log.Fatal(err)
	}
}

func run(args []string, signals <-chan os.Signal) error {
	flags := flag.NewFlagSet("mqtt-gateway", flag.ContinueOnError)
	mqttFile := flags.String("mqtt", "./mqtt.properties", "broker connection and gateway name")
	routesFile := flags.String("gateway", "./config.csv", "CAN to MQTT mapping")
	deviceTypesFile := flags.String("deviceTypes", "./deviceTypes.json", "device names for Home Assistant")
	if err := flags.Parse(args); err != nil {
		return err
	}

	version := strings.TrimSpace(versionFile)
	log.Printf("mqtt-gateway %s", version)

	settings, err := config.ReadSettings(*mqttFile)
	if err != nil {
		return err
	}
	routes, err := routing.ReadRoutes(*routesFile)
	if err != nil {
		return err
	}
	deviceTypes, err := config.ReadDeviceTypes(*deviceTypesFile)
	if err != nil {
		return err
	}

	stats := &gateway.Stats{}
	client := mqtt.NewClient(settings, stats.RecordMQTTError)
	heartbeats := gateway.NewHeartbeats(func(statusTopic string) gateway.Connection {
		return mqtt.ConnectDevice(settings, stats.RecordMQTTError, statusTopic)
	})
	bridge := &gateway.Gateway{
		Name:        settings.GatewayName,
		Routes:      routes,
		DeviceTypes: deviceTypes,
		MQTT:        client,
		Heartbeats:  heartbeats,
		Stats:       stats,
		CANQueue:    make(chan can.Message, canQueueSize),
	}
	sender := can.NewSender(canInterface, stats.RecordCANError)

	client.Connect(routes.Subscriptions(), bridge.HandleMQTT, func() {
		gateway.PublishGatewayDiscovery(client, settings, version)
	})
	go heartbeats.Run(time.Tick(gateway.HeartbeatInterval))
	go stats.Run(client, settings, time.Tick(gateway.StatsInterval))
	go sender.Run(bridge.CANQueue, time.Tick(canRetryInterval))
	go can.Receive(bridge.HandleCAN, stats.RecordCANError, canReconnectDelay)

	<-signals
	return nil
}
