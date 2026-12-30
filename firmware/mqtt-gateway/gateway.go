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
	Publish(topic string, payload []byte, retain bool)
}

type Gateway struct {
	Name        string
	Routes      Routes
	DeviceTypes map[uint8]DeviceType
	MQTT        Publisher
	Heartbeats  *Heartbeats
	Stats       *Stats
	CANQueue    chan Message
}

func (g *Gateway) HandleCAN(message Message) {
	if err := g.canToMQTT(message); err != nil {
		log.Printf("CAN message %d of device %d: %v", message.TopicID, message.DeviceID, err)
		g.Stats.processErrors.Add(1)
		return
	}
	g.Stats.processed.Add(1)
}

func (g *Gateway) HandleMQTT(topic string, payload []byte) {
	if err := g.mqttToCAN(topic, string(payload)); err != nil {
		log.Printf("MQTT message on %s: %v", topic, err)
		g.Stats.processErrors.Add(1)
		return
	}
	g.Stats.processed.Add(1)
}

func (g *Gateway) canToMQTT(message Message) error {
	route := g.Routes.byID(message.TopicID)
	if route == nil {
		return errors.New("unknown topic ID")
	}
	if route.Converter == heartbeat {
		g.Heartbeats.refresh(route.topicFor(message.DeviceID), time.Now())
		return nil
	}
	if entityType, found := strings.CutPrefix(route.Converter, configPrefix); found {
		return g.publishDiscovery(*route, entityType, message)
	}
	converter := converters[route.Converter]
	if len(message.Data) < converter.size {
		return fmt.Errorf("%d bytes are not enough for %s", len(message.Data), route.Converter)
	}
	g.MQTT.Publish(route.topicFor(message.DeviceID), []byte(converter.toMQTT(message.Data)), route.Retain)
	return nil
}

func (g *Gateway) mqttToCAN(topic, payload string) error {
	route, device := g.Routes.byTopic(topic)
	if route == nil {
		return errors.New("unknown topic")
	}
	deviceID, err := strconv.ParseUint(device, 10, 16)
	if err != nil {
		return err
	}
	data, err := converters[route.Converter].toCAN(payload)
	if err != nil {
		return err
	}
	select {
	case g.CANQueue <- Message{TopicID: route.TopicID, DeviceID: uint16(deviceID), Data: data, Setting: route.Retain}:
		return nil
	default:
		return errors.New("the CAN queue is full")
	}
}
