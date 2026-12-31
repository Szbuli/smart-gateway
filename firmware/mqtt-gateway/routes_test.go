package main

import (
	"slices"
	"testing"
)

func TestSubscriptions(t *testing.T) {
	gateway, _ := newTestGateway(t)
	topics := gateway.routes.subscriptions()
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
