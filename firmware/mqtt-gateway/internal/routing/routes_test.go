package routing

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSubscriptions(t *testing.T) {
	routes, err := ReadRoutes("../../config.csv")
	if err != nil {
		t.Fatal(err)
	}
	topics := routes.Subscriptions()
	for topic, want := range map[string]bool{
		"smarthome/relay_controller/+/relay/1/set":                         true,
		"smarthome/relay_controller/+/relay/5/auto_off":                    true,
		"smarthome/relay_controller/+/relay/5/power_outage_memory":         true,
		"smarthome/alarm_controller/config":                                true,
		"smarthome/alarm_controller/+/status":                              false,
		"homeassistant/switch/relay_controller_+/relay_${sensorId}/config": false,
		"": false,
	} {
		if slices.Contains(topics, topic) != want {
			t.Errorf("%s: want %v", topic, want)
		}
	}
}

func TestInvalidRoutes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.csv")
	if _, err := ReadRoutes(file); err == nil {
		t.Error("a missing file was accepted")
	}

	const header = "can-id,mqtt-topic,converter,retain\n"
	for _, content := range []string{
		"",
		"id,topic\n1,a\n",
		header + "1,a\n",
		header + "8192,a,heartbeat,false\n",
		header + "1,a,heartbeat,maybe\n",
		header + "1,a,uint32ToNumber,false\n",
		header + "1,a,config/light,false\n",
		header + "1,a,heartbeat,false\n1,b,heartbeat,false\n",
	} {
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadRoutes(file); err == nil {
			t.Errorf("%q was accepted", content)
		}
	}
}

func TestRouteOfATopic(t *testing.T) {
	routes := Routes{
		{TopicID: 1, Topic: "device/${deviceId}/status", Converter: heartbeat},
		{TopicID: 2, Topic: "device/${deviceId}/state", Converter: "uint8ToOnOff"},
		{TopicID: 3, Topic: "device/config", Converter: "uint16ToNumber"},
		{TopicID: 4, Converter: ignore},
	}
	for _, test := range []struct {
		topic    string
		topicID  uint16
		deviceID string
	}{
		{"device/7/state", 2, "7"},
		{"device/config", 3, "0"},
		{"device/7/status", 0, ""},
		{"device/7/8/state", 0, ""},
		{"other/7/state", 0, ""},
		{"", 0, ""},
	} {
		route, deviceID := routes.ByTopic(test.topic)
		if route == nil {
			route = &Route{}
		}
		if route.TopicID != test.topicID || deviceID != test.deviceID {
			t.Errorf("%s: got %d of device %q", test.topic, route.TopicID, deviceID)
		}
	}
}
