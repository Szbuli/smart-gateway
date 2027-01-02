package main

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"

	paho "github.com/eclipse/paho.mqtt.golang"
)

const (
	statusTopic = "smarthome/rpi/dev/gateway-updater/status"
	updateTopic = "smarthome/rpi/dev/gateway-updater/update"
	deviceTopic = "smarthome/rpi/dev/gateway-updater/can-update"
	selfTopic   = "smarthome/rpi/dev/gateway-updater/self-update"
)

type fakeBroker struct {
	paho.Client
	online   bool
	retained map[string]string
}

func (f *fakeBroker) IsConnectionOpen() bool { return f.online }

func (f *fakeBroker) Disconnect(uint) { f.online = false }

func (f *fakeBroker) Publish(topic string, _ byte, retained bool, payload any) paho.Token {
	if retained {
		f.retained[topic] = string(payload.([]byte))
	}
	return &paho.DummyToken{}
}

func newTestClient(online bool) (*mqttClient, *fakeBroker) {
	broker := &fakeBroker{online: online, retained: map[string]string{}}
	return &mqttClient{
		client:   broker,
		settings: Settings{"broker", "8883", "me", "secret", "smarthome/rpi/", "dev"},
		version:  "1.2.3",
		last:     map[string][]byte{},
	}, broker
}

func (f *fakeBroker) json(t *testing.T, topic string) map[string]any {
	t.Helper()
	var values map[string]any
	if err := json.Unmarshal([]byte(f.retained[topic]), &values); err != nil {
		t.Fatalf("%s: %v", topic, err)
	}
	return values
}

func TestBrokerOptions(t *testing.T) {
	client, broker := newTestClient(true)
	options := client.options()
	if server := options.Servers[0].String(); server != "tls://broker:8883" {
		t.Errorf("connects to %s", server)
	}
	if options.Username != "me" || options.Password != "secret" {
		t.Error("the credentials are not used")
	}
	if !options.WillEnabled || !options.WillRetained || options.WillTopic != statusTopic || string(options.WillPayload) != "offline" {
		t.Errorf("last will is %s: %s", options.WillTopic, options.WillPayload)
	}
	options.OnConnectionLost(nil, errors.New("network is down"))
	options.OnConnect(nil)
	if broker.retained[statusTopic] != "online" {
		t.Error("the updater is not online")
	}
}

func TestDiscovery(t *testing.T) {
	client, broker := newTestClient(true)
	client.publishAll()
	statusConfig := "homeassistant/binary_sensor/gateway-updater_dev/status/config"
	updateConfig := "homeassistant/sensor/gateway-updater_dev/update/config"
	deviceConfig := "homeassistant/sensor/gateway-updater_dev/can-update/config"
	selfConfig := "homeassistant/sensor/gateway-updater_dev/self-update/config"
	if topics := slices.Sorted(maps.Keys(broker.retained)); !slices.Equal(topics, []string{statusConfig, deviceConfig, selfConfig, updateConfig, statusTopic}) {
		t.Fatalf("published %v", topics)
	}
	for config, topic := range map[string]string{statusConfig: statusTopic, updateConfig: updateTopic, deviceConfig: deviceTopic, selfConfig: selfTopic} {
		values := broker.json(t, config)
		if values["unique_id"] != topic || values["state_topic"] != topic {
			t.Errorf("%s: %v", config, values)
		}
		if version := values["device"].(map[string]any)["sw_version"]; version != "1.2.3" {
			t.Errorf("version is %v", version)
		}
	}
}

func TestReport(t *testing.T) {
	client, broker := newTestClient(true)
	client.report(gatewayUpdate, Result{StateUpdated, "all changed services work"})
	values := broker.json(t, updateTopic)
	if values["state"] != "updated" || values["message"] != "all changed services work" || values["time"] == "" {
		t.Errorf("published %v", values)
	}
}

func TestReportIsSentAfterReconnect(t *testing.T) {
	client, broker := newTestClient(false)
	client.report(gatewayUpdate, Result{StateFailed, "no internet"})
	client.report(deviceUpdate, Result{StateCurrent, "nothing to update"})
	if len(broker.retained) != 0 {
		t.Errorf("published %v while offline", broker.retained)
	}
	client.publishAll()
	for topic, state := range map[string]string{updateTopic: "failed", deviceTopic: "current"} {
		if values := broker.json(t, topic); values["state"] != state {
			t.Errorf("%s: published %v", topic, values)
		}
	}
}

func TestForgottenReportIsNotSentAgain(t *testing.T) {
	client, broker := newTestClient(false)
	client.report(selfUpdate, Result{StateCurrent, "nothing to update"})
	client.forget(selfUpdate)
	client.publishAll()
	if _, found := broker.retained[selfTopic]; found {
		t.Error("the old result would overwrite the one of the helper")
	}
}

func TestClose(t *testing.T) {
	client, broker := newTestClient(true)
	client.close()
	if broker.retained[statusTopic] != "offline" || broker.online {
		t.Error("the updater did not go offline")
	}
}
