package main

import (
	"encoding/json"
	"log"
	"sync"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
)

const (
	gatewayUpdate = "update"
	deviceUpdate  = "can-update"
	selfUpdate    = "self-update"
)

type mqttClient struct {
	client   paho.Client
	settings Settings
	version  string

	mutex sync.Mutex
	last  map[string][]byte
}

func connectMQTT(settings Settings, version string) *mqttClient {
	m := &mqttClient{settings: settings, version: version, last: map[string][]byte{}}
	m.client = paho.NewClient(m.options())
	m.client.Connect()
	return m
}

func (m *mqttClient) options() *paho.ClientOptions {
	return m.connection("gateway-updater-").
		SetWill(m.topic("status"), "offline", 0, true).
		SetOnConnectHandler(func(paho.Client) {
			log.Print("connected to the broker")
			m.publishAll()
		})
}

func (m *mqttClient) connection(clientPrefix string) *paho.ClientOptions {
	return paho.NewClientOptions().
		AddBroker("tls://" + m.settings.Host + ":" + m.settings.Port).
		SetClientID(clientPrefix + m.settings.DeviceName).
		SetUsername(m.settings.Username).
		SetPassword(m.settings.Password).
		SetConnectRetry(true).
		SetConnectRetryInterval(30 * time.Second).
		SetMaxReconnectInterval(time.Minute).
		SetConnectionLostHandler(func(_ paho.Client, err error) {
			log.Printf("connection to the broker lost: %v", err)
		})
}

func (m *mqttClient) connected() bool {
	return m.client.IsConnectionOpen()
}

func (m *mqttClient) report(name string, result Result) {
	payload, err := json.Marshal(map[string]string{
		"state":   result.State,
		"message": result.Message,
		"time":    time.Now().Format(time.RFC3339),
	})
	if err != nil {
		log.Print(err)
		return
	}
	m.mutex.Lock()
	m.last[name] = payload
	m.mutex.Unlock()
	if m.connected() {
		m.publish(m.topic(name), payload)
	}
}

func (m *mqttClient) forget(name string) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	delete(m.last, name)
}

func (m *mqttClient) publishLast() {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	for name, payload := range m.last {
		m.publish(m.topic(name), payload)
	}
}

func (m *mqttClient) close() {
	m.publish(m.topic("status"), []byte("offline"))
	m.client.Disconnect(500)
}

func (m *mqttClient) publishAll() {
	name := "Updater - " + m.settings.DeviceName
	device := map[string]string{
		"identifiers":  name,
		"name":         name,
		"model":        "Updater",
		"manufacturer": "zbl",
		"sw_version":   m.version,
	}
	m.publishConfig("binary_sensor", "status", map[string]any{
		"device":       device,
		"device_class": "connectivity",
		"payload_on":   "online",
		"payload_off":  "offline",
	})
	for _, name := range []string{gatewayUpdate, deviceUpdate, selfUpdate} {
		m.publishConfig("sensor", name, map[string]any{
			"device":                device,
			"icon":                  "mdi:update",
			"value_template":        "{{ value_json.state }}",
			"json_attributes_topic": m.topic(name),
		})
	}
	m.publish(m.topic("status"), []byte("online"))
	m.publishLast()
}

func (m *mqttClient) publishConfig(component, object string, config map[string]any) {
	topic := m.topic(object)
	config["unique_id"] = topic
	config["name"] = topic
	config["state_topic"] = topic
	payload, err := json.Marshal(config)
	if err != nil {
		log.Print(err)
		return
	}
	m.publish("homeassistant/"+component+"/gateway-updater_"+m.settings.DeviceName+"/"+object+"/config", payload)
}

func (m *mqttClient) publish(topic string, payload []byte) {
	m.client.Publish(topic, 0, true, payload)
}

func (m *mqttClient) topic(name string) string {
	return m.settings.BaseTopic + m.settings.DeviceName + "/gateway-updater/" + name
}
