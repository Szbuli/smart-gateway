package gateway

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/can"
	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/config"
	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/mqtt"
	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/routing"
)

const (
	gatewayModel = "Mqtt gateway"

	discoverySize                 = 6
	discoverySizeWithAvailability = 8
)

type haDevice struct {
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

type haEntity struct {
	UniqueID          string   `json:"unique_id"`
	Name              string   `json:"name"`
	Platform          string   `json:"platform"`
	Device            haDevice `json:"device"`
	DeviceClass       string   `json:"device_class,omitempty"`
	AvailabilityTopic string   `json:"availability_topic,omitempty"`
	StateTopic        string   `json:"state_topic,omitempty"`
	CommandTopic      string   `json:"command_topic,omitempty"`
	PayloadOn         string   `json:"payload_on,omitempty"`
	PayloadOff        string   `json:"payload_off,omitempty"`
	Unit              string   `json:"unit_of_measurement,omitempty"`
	*numberOptions
}

func newEntity(topic string, device haDevice) haEntity {
	return haEntity{UniqueID: topic, Name: topic, Platform: "mqtt", Device: device}
}

func (e haEntity) withConnectivity() haEntity {
	e.DeviceClass = "connectivity"
	e.PayloadOn = mqtt.Online
	e.PayloadOff = mqtt.Offline
	return e
}

type discoveryRequest struct {
	major, minor, patch uint8
	deviceTypeID        uint8
	stateTopicID        uint16
	hasAvailability     bool
	availabilityTopicID uint16
}

func parseDiscoveryRequest(data []byte) (discoveryRequest, error) {
	if len(data) != discoverySize && len(data) != discoverySizeWithAvailability {
		return discoveryRequest{}, fmt.Errorf("a discovery message cannot have %d bytes", len(data))
	}
	request := discoveryRequest{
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

func (r discoveryRequest) removesEntity() bool {
	return r.major == 0
}

func (r discoveryRequest) version() string {
	return fmt.Sprintf("%d.%d.%d", r.major, r.minor, r.patch)
}

func (g *Gateway) publishDiscovery(route routing.Route, entityType string, message can.Message) error {
	request, err := parseDiscoveryRequest(message.Data)
	if err != nil {
		return err
	}
	state := g.Routes.ByID(request.stateTopicID)
	if state == nil {
		return fmt.Errorf("unknown state topic ID %d", request.stateTopicID)
	}
	discoveryTopic := route.EntityTopicFor(message.DeviceID, request.stateTopicID)
	if request.removesEntity() {
		g.MQTT.Publish(discoveryTopic, nil, route.Retain)
		return nil
	}

	entity := newEntityOfType(entityType, *state, message.DeviceID, g.canDevice(message.DeviceID, request))
	if request.hasAvailability {
		availability := g.Routes.ByID(request.availabilityTopicID)
		if availability == nil {
			return fmt.Errorf("unknown availability topic ID %d", request.availabilityTopicID)
		}
		entity.AvailabilityTopic = availability.TopicFor(message.DeviceID)
	}
	publishEntity(g.MQTT, discoveryTopic, entity, route.Retain)
	return nil
}

func newEntityOfType(entityType string, route routing.Route, deviceID uint16, device haDevice) haEntity {
	topic := route.TopicFor(deviceID)
	entity := newEntity(topic, device)
	switch entityType {
	case routing.SwitchEntity:
		entity.CommandTopic = topic
		entity.StateTopic = strings.TrimSuffix(topic, "/set") + "/state"
	case routing.BinarySensorEntity, routing.SensorEntity:
		entity.StateTopic = topic
	case routing.ConnectivityEntity:
		entity = entity.withConnectivity()
		entity.StateTopic = topic
	case routing.NumberEntity:
		entity.CommandTopic = topic
		entity.StateTopic = topic
		entity.numberOptions = &numberOptions{Mode: "box", Retain: route.Retain, Max: route.MaxNumber()}
	}
	return entity
}

func (g *Gateway) canDevice(deviceID uint16, request discoveryRequest) haDevice {
	deviceType, found := g.DeviceTypes[request.deviceTypeID]
	if !found {
		log.Printf("unknown device type %d", request.deviceTypeID)
		deviceType.Model = "Unknown device"
	}
	id := strconv.Itoa(int(deviceID))
	return haDevice{
		Identifiers:  id,
		Name:         deviceType.Model + " - " + id,
		Model:        deviceType.Model,
		Manufacturer: deviceType.Manufacturer,
		SwVersion:    request.version(),
		ViaDevice:    gatewayIdentifier(g.Name),
	}
}

func gatewayIdentifier(name string) string {
	return gatewayModel + " - " + name
}

func PublishGatewayDiscovery(publisher Publisher, settings config.Settings, version string) {
	identifier := gatewayIdentifier(settings.GatewayName)
	device := haDevice{Identifiers: identifier, Name: identifier, Model: gatewayModel, Manufacturer: "zbl", SwVersion: version}
	node := "/mqtt-gateway_" + settings.GatewayName + "/"

	status := newEntity(settings.Topic("status"), device).withConnectivity()
	status.StateTopic = status.UniqueID
	publishEntity(publisher, "homeassistant/binary_sensor"+node+"status/config", status, true)

	for _, stat := range publishedStats {
		sensor := newEntity(settings.Topic("stats/"+stat.name), device)
		sensor.StateTopic = sensor.UniqueID
		sensor.AvailabilityTopic = settings.Topic("status")
		sensor.Unit = "/h"
		publishEntity(publisher, "homeassistant/sensor"+node+stat.name+"/config", sensor, true)
	}
}

func publishEntity(publisher Publisher, topic string, entity haEntity, retain bool) {
	payload, _ := json.Marshal(entity)
	publisher.Publish(topic, payload, retain)
}
