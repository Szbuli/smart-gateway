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

	settings, err := readSettings(*mqttFile)
	if err != nil {
		return err
	}
	routes, err := readRoutes(*routesFile)
	if err != nil {
		return err
	}
	deviceTypes, err := readDeviceTypes(*deviceTypesFile)
	if err != nil {
		return err
	}

	stats := &Stats{}
	mqtt := newMQTTClient(settings, stats)
	heartbeats := newHeartbeats(func(topic string) connection {
		return connectDevice(settings, stats, topic)
	})
	gateway := &Gateway{
		Name:        settings.GatewayName,
		Routes:      routes,
		DeviceTypes: deviceTypes,
		MQTT:        mqtt,
		Heartbeats:  heartbeats,
		Stats:       stats,
		CANQueue:    make(chan Message, canQueueSize),
	}

	mqtt.connect(routes.subscriptions(), gateway.HandleMQTT, func() {
		publishGatewayDiscovery(mqtt, settings, version)
	})
	go heartbeats.run(time.Tick(heartbeatInterval))
	go stats.run(mqtt, settings, time.Tick(statsInterval))
	go sendCAN(func() (canSocket, error) { return openCANSender(canInterface) }, gateway.CANQueue, stats, time.Tick(canRetryInterval))
	go receiveCAN(openCANReceiver, gateway.HandleCAN, stats, canReconnectDelay)

	<-signals
	return nil
}
