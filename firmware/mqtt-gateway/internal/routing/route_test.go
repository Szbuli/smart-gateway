package routing

import (
	"slices"
	"strconv"
	"testing"
)

func TestValuesFromCAN(t *testing.T) {
	for _, test := range []struct {
		converter string
		data      []byte
		want      string
	}{
		{"uint8ToOnOff", []byte{0}, "OFF"},
		{"uint8ToOnOff", []byte{7}, "ON"},
		{"uint8ToNumber", []byte{200}, "200"},
		{"uint16ToNumber", []byte{1, 2}, "258"},
		{"uint16BigEndianToNumber", []byte{1, 2}, "258"},
		{"uint64ToNumber", []byte{0, 0, 0, 0, 0, 0, 1, 2}, "258"},
	} {
		got, err := Route{Converter: test.converter}.ToMQTT(test.data)
		if err != nil || got != test.want {
			t.Errorf("%s %v: got %q, %v", test.converter, test.data, got, err)
		}
	}
}

func TestValuesToCAN(t *testing.T) {
	for _, test := range []struct {
		converter, payload string
		want               []byte
	}{
		{"uint8ToOnOff", "ON", []byte{1}},
		{"uint8ToOnOff", "OFF", []byte{0}},
		{"uint8ToNumber", "200", []byte{200}},
		{"uint16ToNumber", "258", []byte{2, 1}},
		{"uint16BigEndianToNumber", "258", []byte{1, 2}},
		{"uint64ToNumber", "258", []byte{0, 0, 0, 0, 0, 0, 1, 2}},
	} {
		got, err := Route{Converter: test.converter}.ToCAN(test.payload)
		if err != nil || !slices.Equal(got, test.want) {
			t.Errorf("%s %s: got %v, %v", test.converter, test.payload, got, err)
		}
	}
}

func TestInvalidValuesAreRejected(t *testing.T) {
	for _, converter := range []string{"uint8ToOnOff", "uint8ToNumber", "uint16ToNumber", "uint16BigEndianToNumber",
		"uint64ToNumber", heartbeat, ignore} {
		route := Route{Converter: converter}
		if value, err := route.ToMQTT(nil); err == nil {
			t.Errorf("%s: got %q from an empty message", converter, value)
		}
		if data, err := route.ToCAN("x"); err == nil {
			t.Errorf("%s: got %v from an invalid payload", converter, data)
		}
	}
}

func TestHighestNumberCanBeSent(t *testing.T) {
	for name, converter := range converters {
		if converter.max == 0 {
			continue
		}
		route := Route{Converter: name}
		if data, err := route.ToCAN(strconv.FormatInt(route.MaxNumber(), 10)); err != nil || len(data) != converter.size {
			t.Errorf("%s: got %v, %v", name, data, err)
		}
		if data, err := route.ToCAN(strconv.FormatUint(uint64(route.MaxNumber())+1, 10)); err == nil {
			t.Errorf("%s: a higher number was sent as %v", name, data)
		}
	}
}

func TestTopics(t *testing.T) {
	route := Route{Topic: "homeassistant/sensor/device_${deviceId}/sensor_${sensorId}/config", Converter: "config/sensor"}
	if topic := route.EntityTopicFor(101, 15); topic != "homeassistant/sensor/device_101/sensor_15/config" {
		t.Errorf("got %s", topic)
	}
	if entityType, found := route.EntityType(); !found || entityType != SensorEntity {
		t.Errorf("got %q, %v", entityType, found)
	}
}
