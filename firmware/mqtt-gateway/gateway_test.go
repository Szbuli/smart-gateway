package main

import (
	"encoding/json"
	"maps"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"
)

const (
	sensorTopic    = "smarthome/alarm_controller/101/sensor/1/"
	discoveryTopic = "homeassistant/number/alarm_controller_101/"
)

type recorder struct {
	messages []outgoing
}

func (r *recorder) Publish(topic string, payload []byte, retain bool) {
	r.messages = append(r.messages, outgoing{topic, payload, retain})
}

func (r *recorder) only(t *testing.T) outgoing {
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
	routes, err := readRoutes("config.csv")
	if err != nil {
		t.Fatal(err)
	}
	deviceTypes, err := readDeviceTypes("deviceTypes.json")
	if err != nil {
		t.Fatal(err)
	}
	mqtt := &recorder{}
	return &Gateway{
		Name:        "dev",
		Routes:      routes,
		DeviceTypes: deviceTypes,
		MQTT:        mqtt,
		Heartbeats:  newHeartbeats(func(string) connection { return &fakeConnection{} }),
		Stats:       &Stats{},
		CANQueue:    make(chan Message, 1),
	}, mqtt
}

func receive(gateway *Gateway, topicID uint16, data ...byte) {
	gateway.HandleCAN(Message{TopicID: topicID, DeviceID: 101, Data: data})
}

func discovery(t *testing.T, message outgoing) map[string]any {
	t.Helper()
	config := map[string]any{}
	if err := json.Unmarshal(message.payload, &config); err != nil {
		t.Fatal(err)
	}
	return config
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
		{80, []byte{0, 0, 0, 0, 0, 0, 1, 2}, sensorTopic + "count", "258", false},
	} {
		receive(gateway, test.topicID, test.data...)
		message := mqtt.only(t)
		if message.topic != test.topic || string(message.payload) != test.payload || message.retain != test.retain {
			t.Errorf("%d %v: got %s %s %v", test.topicID, test.data, message.topic, message.payload, message.retain)
		}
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
		for size := range canMaxData + 1 {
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

func TestCounterValueIsNotRetained(t *testing.T) {
	gateway, mqtt := newTestGateway(t)
	receive(gateway, 200, 0, 0, 0, 0, 0, 0, 5, 220)
	if message := mqtt.only(t); message.topic != sensorTopic+"set_count" || message.retain {
		t.Errorf("got %v", message)
	}

	receive(gateway, 53, 1, 0, 0, 1, 0, 200, 0, 47)
	message := mqtt.only(t)
	config := discovery(t, message)
	if message.topic != discoveryTopic+"counter_value_200/config" || !message.retain ||
		config["command_topic"] != sensorTopic+"set_count" || config["retain"] != false {
		t.Errorf("got %s %s", message.topic, message.payload)
	}
}

func TestSensorTypeIsRetained(t *testing.T) {
	gateway, mqtt := newTestGateway(t)
	receive(gateway, 52, 1, 2, 3, 1, 0, 30, 0, 47)
	message := mqtt.only(t)
	config := discovery(t, message)
	device := config["device"].(map[string]any)
	if message.topic != discoveryTopic+"sensor_type_30/config" ||
		config["unique_id"] != sensorTopic+"config" ||
		config["retain"] != true ||
		config["max"] != float64(math.MaxInt64) ||
		config["availability_topic"] != "smarthome/alarm_controller/101/status" ||
		device["name"] != "Alarm controller - 101" ||
		device["sw_version"] != "1.2.3" ||
		device["via_device"] != "Mqtt gateway - dev" {
		t.Errorf("got %s %s", message.topic, message.payload)
	}
}

func TestRemovedEntityIsDeletedFromTheBroker(t *testing.T) {
	gateway, mqtt := newTestGateway(t)
	receive(gateway, 53, 0, 0, 0, 1, 0, 200, 0, 47)
	message := mqtt.only(t)
	if message.topic != discoveryTopic+"counter_value_200/config" || len(message.payload) != 0 || !message.retain {
		t.Errorf("got %v", message)
	}
}

func TestStats(t *testing.T) {
	mqtt := &recorder{}
	settings := Settings{BaseTopic: "smarthome/rpi", GatewayName: "dev"}
	stats := &Stats{}
	stats.processed.Add(10)
	ticks := make(chan time.Time, 2)
	ticks <- time.Time{}
	ticks <- time.Time{}
	close(ticks)
	stats.run(mqtt, settings, ticks)
	for i, want := range []string{"60.00", "48.00"} {
		got := mqtt.messages[4*i+3]
		if got.topic != "smarthome/rpi/dev/mqtt-gateway/stats/processed" || string(got.payload) != want || got.retain {
			t.Errorf("got %s %s, want %s", got.topic, got.payload, want)
		}
	}
}

type fakeConnection struct {
	down, disconnected bool
}

func (c *fakeConnection) connected() bool {
	return !c.down
}

func (c *fakeConnection) disconnect() {
	c.disconnected = true
}

func TestOnlySilentDevicesGoOffline(t *testing.T) {
	connections := map[string]*fakeConnection{}
	heartbeats := newHeartbeats(func(topic string) connection {
		connections[topic] = &fakeConnection{}
		return connections[topic]
	})
	start := time.Now()
	heartbeats.refresh("silent", start)
	heartbeats.refresh("active", start)
	heartbeats.refresh("active", start.Add(time.Minute))

	ticks := make(chan time.Time, 1)
	ticks <- start.Add(71 * time.Second)
	close(ticks)
	heartbeats.run(ticks)

	silent := connections["silent"]
	if !silent.disconnected || connections["active"].disconnected {
		t.Error("the wrong device went offline")
	}
	heartbeats.refresh("silent", start.Add(80*time.Second))
	if connections["silent"] == silent {
		t.Error("the device did not get a new connection")
	}
}

func TestSilentDeviceWaitsForTheBroker(t *testing.T) {
	device := &fakeConnection{down: true}
	heartbeats := newHeartbeats(func(string) connection { return device })
	start := time.Now()
	heartbeats.refresh("silent", start)

	heartbeats.disconnectSilent(start.Add(71 * time.Second))
	if device.disconnected {
		t.Error("the broker was not told that the device is offline")
	}
	device.down = false
	heartbeats.disconnectSilent(start.Add(86 * time.Second))
	if !device.disconnected {
		t.Error("the device did not go offline")
	}
}

func TestDevicesCanAppearDuringTheCheck(t *testing.T) {
	heartbeats := newHeartbeats(func(string) connection { return &fakeConnection{} })
	start := time.Now()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 5000 {
			heartbeats.refresh(strconv.Itoa(i), start)
		}
	}()
	for {
		select {
		case <-done:
			return
		default:
			heartbeats.disconnectSilent(start)
		}
	}
}

func TestDiscoveryOfEachEntityType(t *testing.T) {
	gateway, mqtt := newTestGateway(t)
	const state = "smarthome/alarm_controller/101/sensor/1/state"
	for _, test := range []struct {
		topicID uint16
		topic   string
		want    map[string]any
	}{
		{50, "homeassistant/binary_sensor/alarm_controller_101/sensor_15/config", map[string]any{"state_topic": state}},
		{51, "homeassistant/binary_sensor/alarm_controller_101/status/config", map[string]any{"state_topic": state,
			"device_class": "connectivity", "payload_on": "online", "payload_off": "offline"}},
		{52, "homeassistant/number/alarm_controller_101/sensor_type_15/config", map[string]any{"state_topic": state,
			"command_topic": state, "mode": "box", "retain": false, "min": 0.0, "max": float64(math.MaxInt64)}},
		{70, "homeassistant/sensor/alarm_controller_101/sensor_15/config", map[string]any{"state_topic": state}},
		{122, "homeassistant/switch/relay_controller_101/relay_15/config", map[string]any{"command_topic": state}},
	} {
		receive(gateway, test.topicID, 1, 2, 3, 9, 0, 15)
		message := mqtt.only(t)
		test.want["unique_id"] = state
		test.want["name"] = state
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
		Route{TopicID: 300, Topic: "device/${deviceId}/state", Converter: "uint8ToOnOff"},
		Route{TopicID: 301, Topic: "device/${deviceId}/status", Converter: heartbeat})
	receive(gateway, 50, 1, 2, 3, 1, 1, 44, 1, 45)
	message := mqtt.only(t)
	config := discovery(t, message)
	if message.topic != "homeassistant/binary_sensor/alarm_controller_101/sensor_300/config" ||
		config["state_topic"] != "device/101/state" || config["availability_topic"] != "device/101/status" {
		t.Errorf("got %s %s", message.topic, message.payload)
	}
}

func TestInvalidDiscoveryIsNotPublished(t *testing.T) {
	gateway, mqtt := newTestGateway(t)
	receive(gateway, 50, 1, 2, 3, 1, 0)
	receive(gateway, 50, 1, 2, 3, 1, 0, 15, 0)
	receive(gateway, 50, 1, 2, 3, 1, 0, 255)
	receive(gateway, 50, 1, 2, 3, 1, 0, 15, 0, 255)
	if errors := gateway.Stats.processErrors.Load(); errors != 4 || len(mqtt.messages) != 0 {
		t.Errorf("%d errors, published %v", errors, mqtt.messages)
	}
}

func TestGatewayDiscovery(t *testing.T) {
	mqtt := &recorder{}
	publishGatewayDiscovery(mqtt, Settings{BaseTopic: "smarthome/rpi", GatewayName: "dev"}, "1.2.3")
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
		index := slices.IndexFunc(mqtt.messages, func(m outgoing) bool { return m.topic == topic && m.retain })
		if index < 0 {
			t.Errorf("nothing was published on %s", topic)
		} else if got := discovery(t, mqtt.messages[index]); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v", topic, got)
		}
	}
}

func TestSubscriptions(t *testing.T) {
	gateway, _ := newTestGateway(t)
	topics := gateway.Routes.subscriptions()
	for topic, want := range map[string]bool{
		"smarthome/relay_controller/+/relay/1/set":                         true,
		"smarthome/alarm_controller/config":                                true,
		"smarthome/alarm_controller/+/status":                              false,
		"homeassistant/switch/relay_controller_+/relay_${sensorId}/config": false,
	} {
		if slices.Contains(topics, topic) != want {
			t.Errorf("%s: want %v", topic, want)
		}
	}
}

func TestInvalidFiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	routes := func() error { _, err := readRoutes(file); return err }
	deviceTypes := func() error { _, err := readDeviceTypes(file); return err }
	settings := func() error { _, err := readSettings(file); return err }
	for name, read := range map[string]func() error{"routes": routes, "device types": deviceTypes, "settings": settings} {
		if read() == nil {
			t.Errorf("%s: a missing file was accepted", name)
		}
	}

	const header = "can-id,mqtt-topic,converter,retain\n"
	for _, test := range []struct {
		content string
		read    func() error
	}{
		{"", routes},
		{"id,topic\n1,a\n", routes},
		{header + "1,a\n", routes},
		{header + "8192,a,heartbeat,false\n", routes},
		{header + "1,a,heartbeat,maybe\n", routes},
		{header + "1,a,uint32ToNumber,false\n", routes},
		{header + "1,a,config/light,false\n", routes},
		{header + "1,a,heartbeat,false\n1,b,heartbeat,false\n", routes},
		{"{", deviceTypes},
		{"host=a", settings},
		{"host=a\nport=8883 \nmqttBaseTopic=b\ngatewayName=c", settings},
		{`host=\u12`, settings},
		{`host=\u12x4`, settings},
		{`\u12=a`, settings},
	} {
		write(t, file, test.content)
		if test.read() == nil {
			t.Errorf("%q was accepted", test.content)
		}
	}
}

func TestProperties(t *testing.T) {
	file := filepath.Join(t.TempDir(), "mqtt.properties")
	write(t, file, "# broker\r\n! old\r\nhost=broker.example\r\nport : 8883\n  username user\n"+
		`password=a\\b=c#d\u0021\:\ `+"\n"+
		"mqttBaseTopic=smarthome/\\\n    rpi\n\ngatewayName = dev")
	settings, err := readSettings(file)
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{Host: "broker.example", Port: "8883", Username: "user", Password: `a\b=c#d!: `,
		BaseTopic: "smarthome/rpi", GatewayName: "dev"}
	if settings != want {
		t.Errorf("got %+v", settings)
	}

	write(t, file, "host=a\nport=1\nmqttBaseTopic=b\ngatewayName=c\npassword=\xe9\\u0151\\ud83d\\ude00")
	if settings, err = readSettings(file); err != nil || settings.Password != "éő😀" {
		t.Errorf("got %q, %v", settings.Password, err)
	}

	values, err := parseJavaProperties(`a\ b\=c=\t\n\r\f\x` + "\nempty\nlast=1\\")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"a b=c": "\t\n\r\fx", "empty": "", "last": "1"}; !maps.Equal(values, want) {
		t.Errorf("got %q", values)
	}
}
