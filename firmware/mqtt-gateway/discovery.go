package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
)

const (
	online  = "online"
	offline = "offline"

	gatewayModel = "Mqtt gateway"

	discoverySize                 = 6
	discoverySizeWithAvailability = 8
)

var entityTypes = []string{"switch", "binary_sensor", "connectivity_status", "sensor", "number"}

type Device struct {
	Identifiers  string `json:"identifiers"`
	Name         string `json:"name"`
	Model        string `json:"model,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	SwVersion    string `json:"sw_version"`
	ViaDevice    string `json:"via_device,omitempty"`
}

type NumberOptions struct {
	Mode   string `json:"mode"`
	Retain bool   `json:"retain"`
	Min    int64  `json:"min"`
	Max    int64  `json:"max"`
}

type Entity struct {
	UniqueID          string `json:"unique_id"`
	Name              string `json:"name"`
	Platform          string `json:"platform"`
	Device            Device `json:"device"`
	DeviceClass       string `json:"device_class,omitempty"`
	AvailabilityTopic string `json:"availability_topic,omitempty"`
	StateTopic        string `json:"state_topic,omitempty"`
	CommandTopic      string `json:"command_topic,omitempty"`
	PayloadOn         string `json:"payload_on,omitempty"`
	PayloadOff        string `json:"payload_off,omitempty"`
	Unit              string `json:"unit_of_measurement,omitempty"`
	*NumberOptions
}

func newEntity(topic string, device Device) Entity {
	return Entity{UniqueID: topic, Name: topic, Platform: "mqtt", Device: device}
}

func (e Entity) withConnectivity() Entity {
	e.DeviceClass = "connectivity"
	e.PayloadOn = online
	e.PayloadOff = offline
	return e
}

type DiscoveryRequest struct {
	major, minor, patch uint8
	deviceTypeID        uint8
	stateTopicID        uint16
	hasAvailability     bool
	availabilityTopicID uint16
}

func parseDiscoveryRequest(data []byte) (DiscoveryRequest, error) {
	if len(data) != discoverySize && len(data) != discoverySizeWithAvailability {
		return DiscoveryRequest{}, fmt.Errorf("a discovery message cannot have %d bytes", len(data))
	}
	request := DiscoveryRequest{
		major:        data[0],
		minor:        data[1],
		patch:        data[2],
		deviceTypeID: data[3],
		stateTopicID: binary.BigEndian.Uint16(data[4:]),
	}
	if len(data) == discoverySizeWithAvailability {
		request.hasAvailability = true
		request.availabilityTopicID = binary.BigEndian.Uint16(data[6:])
	}
	return request, nil
}

func (r DiscoveryRequest) removesEntity() bool {
	return r.major == 0
}

func (r DiscoveryRequest) version() string {
	return fmt.Sprintf("%d.%d.%d", r.major, r.minor, r.patch)
}

func (g *Gateway) publishDiscovery(route Route, entityType string, message CANMessage) error {
	request, err := parseDiscoveryRequest(message.data)
	if err != nil {
		return err
	}
	state := g.routes.byID(request.stateTopicID)
	if state == nil {
		return fmt.Errorf("unknown state topic ID %d", request.stateTopicID)
	}
	sensorID := strconv.Itoa(int(request.stateTopicID))
	discoveryTopic := strings.ReplaceAll(route.topicFor(message.deviceID), sensorIDVariable, sensorID)
	if request.removesEntity() {
		g.mqtt.publish(discoveryTopic, nil, route.retain)
		return nil
	}

	entity := newEntityOfType(entityType, state.topicFor(message.deviceID), state.retain, g.canDevice(message.deviceID, request))
	if request.hasAvailability {
		availability := g.routes.byID(request.availabilityTopicID)
		if availability == nil {
			return fmt.Errorf("unknown availability topic ID %d", request.availabilityTopicID)
		}
		entity.AvailabilityTopic = availability.topicFor(message.deviceID)
	}
	publishEntity(g.mqtt, discoveryTopic, entity, route.retain)
	return nil
}

func newEntityOfType(entityType, topic string, retainCommands bool, device Device) Entity {
	entity := newEntity(topic, device)
	switch entityType {
	case "switch":
		entity.CommandTopic = topic
	case "binary_sensor", "sensor":
		entity.StateTopic = topic
	case "connectivity_status":
		entity = entity.withConnectivity()
		entity.StateTopic = topic
	case "number":
		entity.CommandTopic = topic
		entity.StateTopic = topic
		entity.NumberOptions = &NumberOptions{Mode: "box", Retain: retainCommands, Max: math.MaxInt64}
	}
	return entity
}

func (g *Gateway) canDevice(deviceID uint16, request DiscoveryRequest) Device {
	deviceType, found := g.deviceTypes[request.deviceTypeID]
	if !found {
		log.Printf("unknown device type %d", request.deviceTypeID)
		deviceType.Model = "Unknown device"
	}
	id := strconv.Itoa(int(deviceID))
	return Device{
		Identifiers:  id,
		Name:         deviceType.Model + " - " + id,
		Model:        deviceType.Model,
		Manufacturer: deviceType.Manufacturer,
		SwVersion:    request.version(),
		ViaDevice:    gatewayIdentifier(g.name),
	}
}

func gatewayIdentifier(name string) string {
	return gatewayModel + " - " + name
}

func publishGatewayDiscovery(mqtt Publisher, settings Settings, version string) {
	identifier := gatewayIdentifier(settings.gatewayName)
	device := Device{Identifiers: identifier, Name: identifier, Model: gatewayModel, Manufacturer: "zbl", SwVersion: version}
	node := "/mqtt-gateway_" + settings.gatewayName + "/"

	status := newEntity(settings.topic("status"), device).withConnectivity()
	status.StateTopic = status.UniqueID
	publishEntity(mqtt, "homeassistant/binary_sensor"+node+"status/config", status, true)

	for _, stat := range publishedStats {
		sensor := newEntity(settings.topic("stats/"+stat.name), device)
		sensor.StateTopic = sensor.UniqueID
		sensor.AvailabilityTopic = settings.topic("status")
		sensor.Unit = "/h"
		publishEntity(mqtt, "homeassistant/sensor"+node+stat.name+"/config", sensor, true)
	}
}

func publishEntity(mqtt Publisher, topic string, entity Entity, retain bool) {
	payload, _ := json.Marshal(entity)
	mqtt.publish(topic, payload, retain)
}
