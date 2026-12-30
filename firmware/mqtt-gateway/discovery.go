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
)

var entityTypes = []string{"switch", "binary_sensor", "connectivity_status", "sensor", "number"}

type device struct {
	Identifiers  string `json:"identifiers"`
	Name         string `json:"name"`
	Model        string `json:"model,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	SwVersion    string `json:"sw_version"`
	ViaDevice    string `json:"via_device,omitempty"`
}

type numberOptions struct {
	Mode   string `json:"mode"`
	Retain bool   `json:"retain"`
	Min    int64  `json:"min"`
	Max    int64  `json:"max"`
}

type entity struct {
	UniqueID          string `json:"unique_id"`
	Name              string `json:"name"`
	Platform          string `json:"platform"`
	Device            device `json:"device"`
	DeviceClass       string `json:"device_class,omitempty"`
	AvailabilityTopic string `json:"availability_topic,omitempty"`
	StateTopic        string `json:"state_topic,omitempty"`
	CommandTopic      string `json:"command_topic,omitempty"`
	PayloadOn         string `json:"payload_on,omitempty"`
	PayloadOff        string `json:"payload_off,omitempty"`
	Unit              string `json:"unit_of_measurement,omitempty"`
	*numberOptions
}

func newEntity(topic string, device device) entity {
	return entity{UniqueID: topic, Name: topic, Platform: "mqtt", Device: device}
}

func (e entity) withConnectivity() entity {
	e.DeviceClass = "connectivity"
	e.PayloadOn = online
	e.PayloadOff = offline
	return e
}

func (g *Gateway) publishDiscovery(route Route, entityType string, message Message) error {
	data := message.Data
	if len(data) != 6 && len(data) != 8 {
		return fmt.Errorf("a discovery message cannot have %d bytes", len(data))
	}
	stateID := binary.BigEndian.Uint16(data[4:])
	state := g.Routes.byID(stateID)
	if state == nil {
		return fmt.Errorf("unknown state topic ID %d", stateID)
	}
	discoveryTopic := strings.ReplaceAll(route.topicFor(message.DeviceID), sensorIDVariable, strconv.Itoa(int(stateID)))
	if data[0] == 0 {
		g.MQTT.Publish(discoveryTopic, nil, route.Retain)
		return nil
	}

	stateTopic := state.topicFor(message.DeviceID)
	entity := newEntity(stateTopic, g.canDevice(message))
	if len(data) == 8 {
		availabilityID := binary.BigEndian.Uint16(data[6:])
		availability := g.Routes.byID(availabilityID)
		if availability == nil {
			return fmt.Errorf("unknown availability topic ID %d", availabilityID)
		}
		entity.AvailabilityTopic = availability.topicFor(message.DeviceID)
	}

	switch entityType {
	case "switch":
		entity.CommandTopic = stateTopic
	case "binary_sensor", "sensor":
		entity.StateTopic = stateTopic
	case "connectivity_status":
		entity = entity.withConnectivity()
		entity.StateTopic = stateTopic
	case "number":
		entity.CommandTopic = stateTopic
		entity.StateTopic = stateTopic
		entity.numberOptions = &numberOptions{Mode: "box", Retain: state.Retain, Max: math.MaxInt64}
	}
	publishEntity(g.MQTT, discoveryTopic, entity, route.Retain)
	return nil
}

func (g *Gateway) canDevice(message Message) device {
	typeID := message.Data[3]
	deviceType, found := g.DeviceTypes[typeID]
	if !found {
		log.Printf("unknown device type %d", typeID)
		deviceType.Model = "Unknown device"
	}
	id := strconv.Itoa(int(message.DeviceID))
	return device{
		Identifiers:  id,
		Name:         deviceType.Model + " - " + id,
		Model:        deviceType.Model,
		Manufacturer: deviceType.Manufacturer,
		SwVersion:    fmt.Sprintf("%d.%d.%d", message.Data[0], message.Data[1], message.Data[2]),
		ViaDevice:    gatewayIdentifier(g.Name),
	}
}

func gatewayIdentifier(name string) string {
	return gatewayModel + " - " + name
}

func publishGatewayDiscovery(mqtt Publisher, settings Settings, version string) {
	name := gatewayIdentifier(settings.GatewayName)
	device := device{Identifiers: name, Name: name, Model: gatewayModel, Manufacturer: "zbl", SwVersion: version}
	node := "/mqtt-gateway_" + settings.GatewayName + "/"

	status := newEntity(settings.topic("status"), device).withConnectivity()
	status.StateTopic = status.UniqueID
	publishEntity(mqtt, "homeassistant/binary_sensor"+node+"status/config", status, true)

	for _, name := range statNames {
		sensor := newEntity(settings.topic("stats/"+name), device)
		sensor.StateTopic = sensor.UniqueID
		sensor.AvailabilityTopic = settings.topic("status")
		sensor.Unit = "/h"
		publishEntity(mqtt, "homeassistant/sensor"+node+name+"/config", sensor, true)
	}
}

func publishEntity(mqtt Publisher, topic string, entity entity, retain bool) {
	payload, _ := json.Marshal(entity)
	mqtt.Publish(topic, payload, retain)
}
