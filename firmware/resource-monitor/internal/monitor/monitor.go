package monitor

import (
	"context"
	"log"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/config"
	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/mqtt"
	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/sensor"
)

const (
	readInterval    = 5 * time.Second
	publishInterval = time.Minute
	smoothingFactor = 0.2

	ipTopic     = "ip"
	tamperTopic = "tamper"
)

type Publisher interface {
	Publish(topic string, payload []byte, retain bool)
}

type Monitor struct {
	Settings     config.Settings
	Version      string
	MQTT         Publisher
	Sensors      []sensor.Sensor
	Disabled     []sensor.Sensor
	Connections  <-chan string
	TamperStates <-chan sensor.TamperState

	readings     []readings
	availability map[string]string
	tamperState  sensor.TamperState
}

type readings struct {
	values    []float64
	lastError string
}

func (m *Monitor) Run(ctx context.Context) {
	readTicks := time.Tick(readInterval)
	publishTicks := time.Tick(publishInterval)
	m.readings = make([]readings, len(m.Sensors))
	m.availability = map[string]string{}
	m.readSensors()
	for {
		select {
		case address := <-m.Connections:
			m.publishDiscovery()
			m.publish(ipTopic, address, true)
			m.publishAllReadings()
			for _, name := range slices.Sorted(maps.Keys(m.availability)) {
				m.publish(availabilityTopic(name), m.availability[name], true)
			}
		case m.tamperState = <-m.TamperStates:
			m.publishTamper()
			m.setAvailability(sensor.TamperName, m.tamperState != sensor.TamperUnknown)
		case <-readTicks:
			m.readSensors()
		case <-publishTicks:
			m.publishAllReadings()
		case <-ctx.Done():
			return
		}
	}
}

func (m *Monitor) readSensors() {
	for i, source := range m.Sensors {
		values, err := source.Read()
		m.readings[i].update(source, values, err)
		if m.availability[source.Name()] != mqtt.Online {
			m.publishReadings(i)
		}
		m.setAvailability(source.Name(), err == nil)
	}
}

func (m *Monitor) setAvailability(name string, available bool) {
	state := mqtt.Offline
	if available {
		state = mqtt.Online
	}
	if m.availability[name] != state {
		m.availability[name] = state
		m.publish(availabilityTopic(name), state, true)
	}
}

func availabilityTopic(name string) string {
	return "availability/" + name
}

func (r *readings) update(source sensor.Sensor, values []float64, err error) {
	if err != nil {
		if err.Error() != r.lastError {
			log.Printf("%s: %v", source.Name(), err)
		}
		*r = readings{lastError: err.Error()}
		return
	}
	for i, quantity := range source.Quantities() {
		if quantity.Smoothed && r.values != nil {
			values[i] = smoothingFactor*values[i] + (1-smoothingFactor)*r.values[i]
		}
	}
	*r = readings{values: values}
}

func (m *Monitor) publishAllReadings() {
	m.publishTamper()
	for i := range m.Sensors {
		m.publishReadings(i)
	}
}

func (m *Monitor) publishReadings(i int) {
	for j, value := range m.readings[i].values {
		m.publish(m.Sensors[i].Quantities()[j].Topic, format(value), false)
	}
}

func (m *Monitor) publishTamper() {
	if m.tamperState != sensor.TamperUnknown {
		m.publish(tamperTopic, string(m.tamperState), false)
	}
}

func (m *Monitor) publish(topic, payload string, retain bool) {
	m.MQTT.Publish(m.Settings.Topic(topic), []byte(payload), retain)
}

func format(value float64) string {
	return strconv.FormatFloat(math.Round(value*100)/100, 'f', -1, 64)
}
