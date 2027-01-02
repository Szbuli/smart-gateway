package gateway

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/config"
	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/routing"
)

const (
	sensorController  = 1
	unknownDeviceType = 9
)

type version [3]byte

var removal = version{}

func discoveryData(firmware version, deviceType byte, topicIDs ...uint16) []byte {
	data := append(firmware[:], deviceType)
	for _, id := range topicIDs {
		data = binary.BigEndian.AppendUint16(data, id)
	}
	return data
}

func discovery(t *testing.T, message published) map[string]any {
	t.Helper()
	config := map[string]any{}
	if err := json.Unmarshal(message.payload, &config); err != nil {
		t.Fatal(err)
	}
	return config
}

func TestCounterValueIsNotRetained(t *testing.T) {
	gateway, mqtt := newTestGateway(t)
	receive(gateway, 200, 0, 0, 0, 0, 0, 0, 5, 220)
	if message := mqtt.only(t); message.topic != sensorTopic+"set_count" || message.retain {
		t.Errorf("got %v", message)
	}

	receive(gateway, 53, discoveryData(version{1, 0, 0}, sensorController, 200, 47)...)
	message := mqtt.only(t)
	config := discovery(t, message)
	if message.topic != discoveryTopic+"counter_value_200/config" || !message.retain ||
		config["command_topic"] != sensorTopic+"set_count" || config["retain"] != false ||
		config["max"] != float64(math.MaxInt64) {
		t.Errorf("got %s %s", message.topic, message.payload)
	}
}

func TestSensorTypeIsRetained(t *testing.T) {
	gateway, mqtt := newTestGateway(t)
	receive(gateway, 52, discoveryData(version{1, 2, 3}, sensorController, 30, 47)...)
	message := mqtt.only(t)
	config := discovery(t, message)
	device := config["device"].(map[string]any)
	if message.topic != discoveryTopic+"sensor_type_30/config" ||
		config["unique_id"] != sensorTopic+"config" ||
		config["retain"] != true ||
		config["max"] != 255.0 ||
		config["availability_topic"] != "smarthome/alarm_controller/101/status" ||
		device["name"] != "Sensor controller - 101" ||
		device["sw_version"] != "1.2.3" ||
		device["via_device"] != "Mqtt gateway - dev" {
		t.Errorf("got %s %s", message.topic, message.payload)
	}
}

func TestRemovedEntityIsDeletedFromTheBroker(t *testing.T) {
	gateway, mqtt := newTestGateway(t)
	receive(gateway, 53, discoveryData(removal, sensorController, 200, 47)...)
	message := mqtt.only(t)
	if message.topic != discoveryTopic+"counter_value_200/config" || len(message.payload) != 0 || !message.retain {
		t.Errorf("got %v", message)
	}
}

func TestDiscoveryOfEachEntityType(t *testing.T) {
	gateway, mqtt := newTestGateway(t)
	const (
		state   = "smarthome/alarm_controller/101/sensor/1/state"
		relay   = "smarthome/relay_controller/101/relay/5/"
		autoOff = relay + "auto_off"
	)
	for _, test := range []struct {
		topicID  uint16
		entityID uint16
		uniqueID string
		topic    string
		want     map[string]any
	}{
		{50, 15, state, "homeassistant/binary_sensor/alarm_controller_101/sensor_15/config", map[string]any{"state_topic": state}},
		{51, 15, state, "homeassistant/binary_sensor/alarm_controller_101/status/config", map[string]any{"state_topic": state,
			"device_class": "connectivity", "payload_on": "online", "payload_off": "offline"}},
		{124, 155, autoOff, "homeassistant/number/relay_controller_101/auto_off_155/config", map[string]any{"state_topic": autoOff,
			"command_topic": autoOff, "mode": "box", "retain": true, "min": 0.0, "max": 65535.0}},
		{70, 15, state, "homeassistant/sensor/alarm_controller_101/sensor_15/config", map[string]any{"state_topic": state}},
		{122, 105, relay + "set", "homeassistant/switch/relay_controller_101/relay_105/config", map[string]any{
			"state_topic": relay + "state", "command_topic": relay + "set"}},
	} {
		receive(gateway, test.topicID, discoveryData(version{1, 2, 3}, unknownDeviceType, test.entityID)...)
		message := mqtt.only(t)
		test.want["unique_id"] = test.uniqueID
		test.want["name"] = test.uniqueID
		test.want["platform"] = "mqtt"
		test.want["device"] = map[string]any{"identifiers": "101", "name": "Unknown device - 101",
			"model": "Unknown device", "sw_version": "1.2.3", "via_device": "Mqtt gateway - dev"}
		if got := discovery(t, message); message.topic != test.topic || !message.retain || !reflect.DeepEqual(got, test.want) {
			t.Errorf("got %s %s", message.topic, message.payload)
		}
	}
}

func TestDiscoveryOfTopicIDsAbove255(t *testing.T) {
	gateway, mqtt := newTestGateway(t)
	gateway.Routes = append(gateway.Routes,
		routing.Route{TopicID: 400, Topic: "device/${deviceId}/state", Converter: "uint8ToOnOff"},
		routing.Route{TopicID: 401, Topic: "device/${deviceId}/status", Converter: "heartbeat"})
	receive(gateway, 50, discoveryData(version{1, 2, 3}, sensorController, 400, 401)...)
	message := mqtt.only(t)
	config := discovery(t, message)
	if message.topic != "homeassistant/binary_sensor/alarm_controller_101/sensor_400/config" ||
		config["state_topic"] != "device/101/state" || config["availability_topic"] != "device/101/status" {
		t.Errorf("got %s %s", message.topic, message.payload)
	}
}

func TestInvalidDiscoveryIsNotPublished(t *testing.T) {
	gateway, mqtt := newTestGateway(t)
	const unknownTopicID = 255
	tooShort := discoveryData(version{1, 2, 3}, sensorController, 15)[:5]
	incomplete := discoveryData(version{1, 2, 3}, sensorController, 15, 47)[:7]
	receive(gateway, 50, tooShort...)
	receive(gateway, 50, incomplete...)
	receive(gateway, 50, discoveryData(version{1, 2, 3}, sensorController, unknownTopicID)...)
	receive(gateway, 50, discoveryData(version{1, 2, 3}, sensorController, 15, unknownTopicID)...)
	if errors := gateway.Stats.processErrors.Load(); errors != 4 || len(mqtt.messages) != 0 {
		t.Errorf("%d errors, published %v", errors, mqtt.messages)
	}
}

func TestGatewayDiscovery(t *testing.T) {
	mqtt := &recorder{}
	PublishGatewayDiscovery(mqtt, config.Settings{BaseTopic: "smarthome/rpi", GatewayName: "dev"}, "1.2.3")
	if len(mqtt.messages) != 5 {
		t.Fatalf("got %v", mqtt.messages)
	}
	const base = "smarthome/rpi/dev/mqtt-gateway/"
	device := map[string]any{"identifiers": "Mqtt gateway - dev", "name": "Mqtt gateway - dev",
		"model": "Mqtt gateway", "manufacturer": "zbl", "sw_version": "1.2.3"}
	for topic, want := range map[string]map[string]any{
		"homeassistant/binary_sensor/mqtt-gateway_dev/status/config": {"unique_id": base + "status", "name": base + "status",
			"platform": "mqtt", "device": device, "device_class": "connectivity", "state_topic": base + "status",
			"payload_on": "online", "payload_off": "offline"},
		"homeassistant/sensor/mqtt-gateway_dev/can-error/config": {"unique_id": base + "stats/can-error",
			"name": base + "stats/can-error", "platform": "mqtt", "device": device, "state_topic": base + "stats/can-error",
			"availability_topic": base + "status", "unit_of_measurement": "/h"},
	} {
		index := slices.IndexFunc(mqtt.messages, func(m published) bool { return m.topic == topic && m.retain })
		if index < 0 {
			t.Errorf("nothing was published on %s", topic)
		} else if got := discovery(t, mqtt.messages[index]); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v", topic, got)
		}
	}
}
