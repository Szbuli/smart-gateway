package gateway

import (
	"errors"
	"log"
	"strconv"
	"time"

	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/can"
	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/config"
	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/routing"
)

type Publisher interface {
	Publish(topic string, payload []byte, retain bool)
}

type Gateway struct {
	Name        string
	Routes      routing.Routes
	DeviceTypes map[uint8]config.DeviceType
	MQTT        Publisher
	Heartbeats  *Heartbeats
	Stats       *Stats
	CANQueue    chan can.Message
}

func (g *Gateway) HandleCAN(message can.Message) {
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

func (g *Gateway) canToMQTT(message can.Message) error {
	route := g.Routes.ByID(message.TopicID)
	if route == nil {
		return errors.New("unknown topic ID")
	}
	if route.IsIgnored() {
		return nil
	}
	if route.IsHeartbeat() {
		g.Heartbeats.deviceSeen(route.TopicFor(message.DeviceID), time.Now())
		return nil
	}
	if entityType, found := route.EntityType(); found {
		return g.publishDiscovery(*route, entityType, message)
	}
	payload, err := route.ToMQTT(message.Data)
	if err != nil {
		return err
	}
	g.MQTT.Publish(route.TopicFor(message.DeviceID), []byte(payload), route.Retain)
	return nil
}

func (g *Gateway) mqttToCAN(topic, payload string) error {
	route, device := g.Routes.ByTopic(topic)
	if route == nil {
		return errors.New("unknown topic")
	}
	deviceID, err := strconv.ParseUint(device, 10, 16)
	if err != nil {
		return err
	}
	data, err := route.ToCAN(payload)
	if err != nil {
		return err
	}
	message := can.Message{TopicID: route.TopicID, DeviceID: uint16(deviceID), Data: data, RetryUntilSent: route.Retain}
	select {
	case g.CANQueue <- message:
		return nil
	default:
		return errors.New("the CAN queue is full")
	}
}
