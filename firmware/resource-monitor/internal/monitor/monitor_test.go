package monitor

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/config"
	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/sensor"
)

//go:embed testdata/discovery.json
var expectedDiscovery []byte

type message struct {
	topic, payload string
	retained       bool
}

type fakePublisher struct {
	mutex    sync.Mutex
	messages []message
}

func (p *fakePublisher) Publish(topic string, payload []byte, retain bool) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	p.messages = append(p.messages, message{topic, string(payload), retain})
}

func (p *fakePublisher) take() []message {
	synctest.Wait()
	p.mutex.Lock()
	defer p.mutex.Unlock()
	messages := p.messages
	p.messages = nil
	return slices.DeleteFunc(messages, func(m message) bool { return strings.HasPrefix(m.topic, "homeassistant/") })
}

type fakeSensor struct {
	mutex  sync.Mutex
	values []float64
	err    error
}

func (s *fakeSensor) set(err error, values ...float64) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.values, s.err = values, err
}

func (s *fakeSensor) Name() string { return "fake" }

func (s *fakeSensor) Quantities() []sensor.Quantity {
	return []sensor.Quantity{{ID: "temperature", Topic: "temperature", Smoothed: true}, {ID: "load", Topic: "load"}}
}

func (s *fakeSensor) Read() ([]float64, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return slices.Clone(s.values), s.err
}

type fixture struct {
	*testing.T
	publisher   *fakePublisher
	sensor      *fakeSensor
	connections chan string
	tamper      chan sensor.TamperState
}

func (f *fixture) expect(want ...message) {
	f.Helper()
	for i := range want {
		want[i].topic = "smarthome/rpi/dev/resource-monitor/" + want[i].topic
	}
	if got := f.publisher.take(); !slices.Equal(got, want) {
		f.Errorf("published %v, expected %v", got, want)
	}
}

func testMonitor(t *testing.T, test func(f *fixture)) {
	synctest.Test(t, func(t *testing.T) {
		f := &fixture{t, &fakePublisher{}, &fakeSensor{values: []float64{20, 150}}, make(chan string), make(chan sensor.TamperState)}
		m := &Monitor{
			Settings:     config.Settings{BaseTopic: "smarthome/rpi/", DeviceName: "dev", Tamper: true},
			MQTT:         f.publisher,
			Sensors:      []sensor.Sensor{f.sensor},
			Connections:  f.connections,
			TamperStates: f.tamper,
		}
		ctx, cancel := context.WithCancel(t.Context())
		go m.Run(ctx)
		time.Sleep(time.Second)
		f.expect(message{"temperature", "20", false}, message{"load", "150", false}, message{"availability/fake", "online", true})
		test(f)
		cancel()
		synctest.Wait()
	})
}

func TestReadingsArePublishedEveryMinute(t *testing.T) {
	testMonitor(t, func(f *fixture) {
		f.sensor.set(nil, 30, 200.456)
		time.Sleep(5 * time.Second)
		f.sensor.set(nil, 22, 45)
		time.Sleep(50 * time.Second)
		f.expect()
		time.Sleep(5 * time.Second)
		f.expect(message{"temperature", "22", false}, message{"load", "45", false})
	})
}

func TestSmoothing(t *testing.T) {
	testMonitor(t, func(f *fixture) {
		f.sensor.set(nil, 31, 200.456)
		time.Sleep(5 * time.Second)
		f.connections <- "192.0.2.10"
		f.expect(message{"ip", "192.0.2.10", true}, message{"temperature", "22.2", false}, message{"load", "200.46", false}, message{"availability/fake", "online", true})
	})
}

func TestEveryConnectionPublishesTheState(t *testing.T) {
	testMonitor(t, func(f *fixture) {
		f.tamper <- sensor.TamperOpened
		f.expect(message{"tamper", "ON", false}, message{"availability/tamper", "online", true})
		f.tamper <- sensor.TamperClosed
		f.expect(message{"tamper", "OFF", false})
		for _, address := range []string{"192.0.2.10", "192.0.2.11"} {
			f.connections <- address
			f.expect(message{"ip", address, true},
				message{"tamper", "OFF", false}, message{"temperature", "20", false}, message{"load", "150", false},
				message{"availability/fake", "online", true}, message{"availability/tamper", "online", true})
		}
	})
}

func TestTamperStateIsRepeatedEveryMinute(t *testing.T) {
	testMonitor(t, func(f *fixture) {
		f.tamper <- sensor.TamperOpened
		f.expect(message{"tamper", "ON", false}, message{"availability/tamper", "online", true})
		time.Sleep(time.Minute)
		f.expect(message{"tamper", "ON", false}, message{"temperature", "20", false}, message{"load", "150", false})
	})
}

func TestBrokenTamperIsUnavailable(t *testing.T) {
	testMonitor(t, func(f *fixture) {
		f.tamper <- sensor.TamperClosed
		f.expect(message{"tamper", "OFF", false}, message{"availability/tamper", "online", true})
		f.tamper <- sensor.TamperUnknown
		f.expect(message{"availability/tamper", "offline", true})
		f.connections <- "192.0.2.10"
		f.expect(message{"ip", "192.0.2.10", true},
			message{"temperature", "20", false}, message{"load", "150", false},
			message{"availability/fake", "online", true}, message{"availability/tamper", "offline", true})
		f.tamper <- sensor.TamperClosed
		f.expect(message{"tamper", "OFF", false}, message{"availability/tamper", "online", true})
	})
}

func TestBrokenSensorIsUnavailable(t *testing.T) {
	testMonitor(t, func(f *fixture) {
		f.sensor.set(errors.New("no answer"))
		time.Sleep(2 * time.Minute)
		f.expect(message{"availability/fake", "offline", true})
		f.connections <- "192.0.2.10"
		f.expect(message{"ip", "192.0.2.10", true}, message{"availability/fake", "offline", true})
		f.sensor.set(nil, 40, 100)
		time.Sleep(5 * time.Second)
		f.expect(message{"temperature", "40", false}, message{"load", "100", false}, message{"availability/fake", "online", true})
		f.connections <- "192.0.2.10"
		f.expect(message{"ip", "192.0.2.10", true}, message{"temperature", "40", false}, message{"load", "100", false}, message{"availability/fake", "online", true})
	})
}

func TestDiscovery(t *testing.T) {
	var want map[string]map[string]any
	if err := json.Unmarshal(expectedDiscovery, &want); err != nil {
		t.Fatal(err)
	}
	publisher := &fakePublisher{}
	m := &Monitor{
		Settings: config.Settings{BaseTopic: "smarthome/rpi/", DeviceName: "dev", Tamper: true},
		Version:  "2.0.0",
		MQTT:     publisher,
		Sensors:  []sensor.Sensor{sensor.NewCoreTemperature(), sensor.NewCoreLoad(), sensor.NewDiskUsage(), sensor.NewBME280(), sensor.NewINA219()},
	}
	m.publishDiscovery()
	got := map[string]map[string]any{}
	for _, message := range publisher.messages {
		var values map[string]any
		if err := json.Unmarshal([]byte(message.payload), &values); err != nil {
			t.Fatal(err)
		}
		if !message.retained {
			t.Errorf("%s is not retained", message.topic)
		}
		got[message.topic] = values
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("published %v, expected %v", got, want)
	}
}

func TestDisabledSensorsAreRemoved(t *testing.T) {
	publisher := &fakePublisher{}
	m := &Monitor{Settings: config.Settings{DeviceName: "dev"}, MQTT: publisher, Disabled: []sensor.Sensor{sensor.NewINA219()}}
	m.publishDiscovery()
	var removed []string
	for _, message := range publisher.messages {
		if message.payload == "" && message.retained {
			removed = append(removed, message.topic)
		}
	}
	want := []string{
		"homeassistant/binary_sensor/resource-monitor_dev/tamper/config",
		"dev/resource-monitor/availability/tamper",
		"homeassistant/sensor/resource-monitor_dev/voltage/config",
		"homeassistant/sensor/resource-monitor_dev/current/config",
		"homeassistant/sensor/resource-monitor_dev/power/config",
		"dev/resource-monitor/availability/ina219",
	}
	if !slices.Equal(removed, want) || len(publisher.messages) != len(want)+2 {
		t.Errorf("removed %v of %d, expected %v", removed, len(publisher.messages), want)
	}
}
