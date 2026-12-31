package main

import (
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"
)

type Publisher interface {
	publish(topic string, payload []byte, retain bool)
}

type Gateway struct {
	name        string
	routes      Routes
	deviceTypes map[uint8]DeviceType
	mqtt        Publisher
	heartbeats  *Heartbeats
	stats       *Stats
	canQueue    chan CANMessage
}

func (g *Gateway) handleCAN(message CANMessage) {
	if err := g.canToMQTT(message); err != nil {
		log.Printf("CAN message %d of device %d: %v", message.topicID, message.deviceID, err)
		g.stats.processErrors.Add(1)
		return
	}
	g.stats.processed.Add(1)
}

func (g *Gateway) handleMQTT(topic string, payload []byte) {
	if err := g.mqttToCAN(topic, string(payload)); err != nil {
		log.Printf("MQTT message on %s: %v", topic, err)
		g.stats.processErrors.Add(1)
		return
	}
	g.stats.processed.Add(1)
}

func (g *Gateway) canToMQTT(message CANMessage) error {
	route := g.routes.byID(message.topicID)
	if route == nil {
		return errors.New("unknown topic ID")
	}
	if route.converter == heartbeat {
		g.heartbeats.deviceSeen(route.topicFor(message.deviceID), time.Now())
		return nil
	}
	if entityType, found := strings.CutPrefix(route.converter, configPrefix); found {
		return g.publishDiscovery(*route, entityType, message)
	}
	converter := converters[route.converter]
	if len(message.data) < converter.size {
		return fmt.Errorf("%d bytes are not enough for %s", len(message.data), route.converter)
	}
	g.mqtt.publish(route.topicFor(message.deviceID), []byte(converter.toMQTT(message.data)), route.retain)
	return nil
}

func (g *Gateway) mqttToCAN(topic, payload string) error {
	route, device := g.routes.byTopic(topic)
	if route == nil {
		return errors.New("unknown topic")
	}
	deviceID, err := strconv.ParseUint(device, 10, 16)
	if err != nil {
		return err
	}
	data, err := converters[route.converter].toCAN(payload)
	if err != nil {
		return err
	}
	message := CANMessage{topicID: route.topicID, deviceID: uint16(deviceID), data: data, retryUntilSent: route.retain}
	select {
	case g.canQueue <- message:
		return nil
	default:
		return errors.New("the CAN queue is full")
	}
}
