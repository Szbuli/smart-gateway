package monitor

import (
	"encoding/json"

	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/mqtt"
	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/sensor"
)

type haDevice struct {
	Identifiers  string `json:"identifiers"`
	Name         string `json:"name"`
	Model        string `json:"model"`
	Manufacturer string `json:"manufacturer"`
	SwVersion    string `json:"sw_version"`
}

type haAvailability struct {
	Topic string `json:"topic"`
}

type haEntity struct {
	UniqueID         string           `json:"unique_id"`
	Name             string           `json:"name"`
	Platform         string           `json:"platform"`
	Device           haDevice         `json:"device"`
	StateTopic       string           `json:"state_topic"`
	Availability     []haAvailability `json:"availability,omitempty"`
	AvailabilityMode string           `json:"availability_mode,omitempty"`
	DeviceClass      string           `json:"device_class,omitempty"`
	Unit             string           `json:"unit_of_measurement,omitempty"`
	PayloadOn        string           `json:"payload_on,omitempty"`
	PayloadOff       string           `json:"payload_off,omitempty"`
}

func (m *Monitor) publishDiscovery() {
	status := m.newEntity("status")
	status.Availability = nil
	status.AvailabilityMode = ""
	status.DeviceClass = "connectivity"
	status.PayloadOn = mqtt.Online
	status.PayloadOff = mqtt.Offline
	m.publishEntity("binary_sensor", "status", status)

	m.publishEntity("sensor", "ipAddress", m.newEntity(ipTopic))

	if m.Settings.Tamper {
		tamper := m.newEntity(tamperTopic, availabilityTopic(sensor.TamperName))
		tamper.DeviceClass = "lock"
		m.publishEntity("binary_sensor", "tamper", tamper)
	} else {
		m.removeEntity("binary_sensor", "tamper")
		m.publish(availabilityTopic(sensor.TamperName), "", true)
	}

	for _, source := range m.Sensors {
		for _, quantity := range source.Quantities() {
			entity := m.newEntity(quantity.Topic, availabilityTopic(source.Name()))
			entity.Unit = quantity.Unit
			entity.DeviceClass = quantity.DeviceClass
			m.publishEntity("sensor", quantity.ID, entity)
		}
	}
	for _, source := range m.Disabled {
		for _, quantity := range source.Quantities() {
			m.removeEntity("sensor", quantity.ID)
		}
		m.publish(availabilityTopic(source.Name()), "", true)
	}
}

func (m *Monitor) newEntity(topic string, availabilityTopics ...string) haEntity {
	const model = "Resource monitor"
	stateTopic := m.Settings.Topic(topic)
	identifier := model + " - " + m.Settings.DeviceName
	availability := []haAvailability{{m.Settings.Topic("status")}}
	for _, name := range availabilityTopics {
		availability = append(availability, haAvailability{m.Settings.Topic(name)})
	}
	return haEntity{
		UniqueID:         stateTopic,
		Name:             stateTopic,
		Platform:         "mqtt",
		StateTopic:       stateTopic,
		Availability:     availability,
		AvailabilityMode: "all",
		Device: haDevice{
			Identifiers:  identifier,
			Name:         identifier,
			Model:        model,
			Manufacturer: "zbl",
			SwVersion:    m.Version,
		},
	}
}

func (m *Monitor) publishEntity(component, id string, entity haEntity) {
	payload, _ := json.Marshal(entity)
	m.MQTT.Publish(m.discoveryTopic(component, id), payload, true)
}

func (m *Monitor) removeEntity(component, id string) {
	m.MQTT.Publish(m.discoveryTopic(component, id), nil, true)
}

func (m *Monitor) discoveryTopic(component, id string) string {
	return "homeassistant/" + component + "/resource-monitor_" + m.Settings.DeviceName + "/" + id + "/config"
}
