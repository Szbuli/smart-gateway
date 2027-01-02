package gateway

import (
	"testing"

	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/can"
	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/config"
	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/routing"
)

const (
	sensorTopic    = "smarthome/alarm_controller/101/sensor/1/"
	discoveryTopic = "homeassistant/number/alarm_controller_101/"
)

type published struct {
	topic   string
	payload []byte
	retain  bool
}

type recorder struct {
	messages []published
}

func (r *recorder) Publish(topic string, payload []byte, retain bool) {
	r.messages = append(r.messages, published{topic, payload, retain})
}

func (r *recorder) only(t *testing.T) published {
	t.Helper()
	if len(r.messages) != 1 {
		t.Fatalf("%d messages were published: %v", len(r.messages), r.messages)
	}
	message := r.messages[0]
	r.messages = nil
	return message
}

func newTestGateway(t *testing.T) (*Gateway, *recorder) {
	t.Helper()
	routes, err := routing.ReadRoutes("../../config.csv")
	if err != nil {
		t.Fatal(err)
	}
	deviceTypes, err := config.ReadDeviceTypes("../../deviceTypes.json")
	if err != nil {
		t.Fatal(err)
	}
	mqtt := &recorder{}
	return &Gateway{
		Name:        "dev",
		Routes:      routes,
		DeviceTypes: deviceTypes,
		MQTT:        mqtt,
		Heartbeats:  NewHeartbeats(func(string) Connection { return &fakeConnection{} }),
		Stats:       &Stats{},
		CANQueue:    make(chan can.Message, 1),
	}, mqtt
}

func receive(gateway *Gateway, topicID uint16, data ...byte) {
	gateway.HandleCAN(can.Message{TopicID: topicID, DeviceID: 101, Data: data})
}

func TestCANToMQTT(t *testing.T) {
	gateway, mqtt := newTestGateway(t)
	for _, test := range []struct {
		topicID uint16
		data    []byte
		topic   string
		payload string
		retain  bool
	}{
		{15, []byte{0}, sensorTopic + "state", "OFF", false},
		{15, []byte{7}, sensorTopic + "state", "ON", false},
		{30, []byte{200}, sensorTopic + "config", "200", true},
		{14, []byte{0, 47}, "smarthome/alarm_controller/config", "47", false},
		{14, []byte{1, 2}, "smarthome/alarm_controller/config", "258", false},
		{131, []byte{1}, "smarthome/relay_controller/101/relay/1/state", "ON", false},
		{166, []byte{1, 2}, "smarthome/relay_controller/101/relay/16/auto_off", "258", true},
		{80, []byte{0, 0, 0, 0, 0, 0, 1, 2}, sensorTopic + "count", "258", false},
	} {
		receive(gateway, test.topicID, test.data...)
		message := mqtt.only(t)
		if message.topic != test.topic || string(message.payload) != test.payload || message.retain != test.retain {
			t.Errorf("%d %v: got %s %s %v", test.topicID, test.data, message.topic, message.payload, message.retain)
		}
	}
}

func TestFirmwareUpdateMessagesAreIgnored(t *testing.T) {
	gateway, mqtt := newTestGateway(t)
	for _, topicID := range []uint16{300, 301, 302, 310, 311, 312} {
		receive(gateway, topicID, 16, 0, 0, 1)
	}
	if errors := gateway.Stats.processErrors.Load(); errors != 0 || len(mqtt.messages) != 0 {
		t.Errorf("%d errors, published %v", errors, mqtt.messages)
	}
}

func TestMQTTToCAN(t *testing.T) {
	gateway, _ := newTestGateway(t)
	for _, test := range []struct {
		topic, payload    string
		topicID, deviceID uint16
		data              string
	}{
		{"smarthome/relay_controller/3/relay/16/set", "ON", 116, 3, "\x01"},
		{"smarthome/relay_controller/3/relay/1/set", "OFF", 101, 3, "\x00"},
		{"smarthome/relay_controller/3/relay/1/auto_off", "1800", 151, 3, "\x07\x08"},
		{"smarthome/relay_controller/3/relay/16/power_outage_memory", "ON", 186, 3, "\x01"},
		{"smarthome/alarm_controller/65535/sensor/1/config", "3", 30, 65535, "\x03"},
		{"smarthome/alarm_controller/config", "258", 14, 0, "\x02\x01"},
		{"smarthome/alarm_controller/5/sensor/1/set_count", "258", 200, 5, "\x00\x00\x00\x00\x00\x00\x01\x02"},
	} {
		gateway.HandleMQTT(test.topic, []byte(test.payload))
		select {
		case message := <-gateway.CANQueue:
			if message.TopicID != test.topicID || message.DeviceID != test.deviceID || string(message.Data) != test.data {
				t.Errorf("%s %s: got %v", test.topic, test.payload, message)
			}
		default:
			t.Errorf("%s %s: nothing was sent", test.topic, test.payload)
		}
	}
}

func TestInvalidMQTTMessagesAreNotSent(t *testing.T) {
	gateway, _ := newTestGateway(t)
	messages := [][2]string{
		{"smarthome/relay_controller/3/relay/1/set", "on"},
		{"smarthome/relay_controller/3/relay/1/set", ""},
		{"smarthome/relay_controller/3/relay/1/auto_off", "65536"},
		{"smarthome/alarm_controller/5/sensor/1/config", "x"},
		{"smarthome/alarm_controller/5/sensor/1/config", "256"},
		{"smarthome/alarm_controller/5/sensor/1/config", "-1"},
		{"smarthome/alarm_controller/config", "65536"},
		{"smarthome/relay_controller/abc/relay/1/set", "ON"},
		{"smarthome/relay_controller/65536/relay/1/set", "ON"},
		{"smarthome/relay_controller/3/status", "online"},
		{"smarthome/unknown", "ON"},
	}
	for _, message := range messages {
		gateway.HandleMQTT(message[0], []byte(message[1]))
	}
	if len(gateway.CANQueue) != 0 {
		t.Errorf("sent %v", <-gateway.CANQueue)
	}
	if errors := gateway.Stats.processErrors.Load(); errors != int64(len(messages)) {
		t.Errorf("%d errors were counted", errors)
	}
}

func TestFullCANQueueDoesNotBlock(t *testing.T) {
	gateway, _ := newTestGateway(t)
	for range 3 {
		gateway.HandleMQTT("smarthome/relay_controller/3/relay/1/set", []byte("ON"))
	}
	if processed, errors := gateway.Stats.processed.Load(), gateway.Stats.processErrors.Load(); processed != 1 || errors != 2 {
		t.Errorf("processed %d, errors %d", processed, errors)
	}
}

func TestAnyCANMessageIsSafe(t *testing.T) {
	gateway, _ := newTestGateway(t)
	for topicID := range uint16(256) {
		for size := range 9 {
			for _, value := range []byte{0, 1, 47, 255} {
				data := make([]byte, size)
				for i := range data {
					data[i] = value
				}
				receive(gateway, topicID, data...)
			}
		}
	}
}
