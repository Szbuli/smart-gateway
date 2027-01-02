package canota

import (
	"fmt"
	"os"
	"testing"
	"time"
)

func testInterface(t *testing.T) string {
	t.Helper()
	name := os.Getenv("TEST_CAN_INTERFACE")
	if name == "" {
		t.Skip("TEST_CAN_INTERFACE is not set")
	}
	return name
}

func openTestBus(t *testing.T, device Device) *socketBus {
	t.Helper()
	bus, err := OpenBus(testInterface(t), device)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bus.Close() })
	return bus
}

// sender has the topic ID at the place of the first topic of the device, so Send(0, ...) uses it.
func sender(t *testing.T, topic, id uint16) *socketBus {
	bus := openTestBus(t, Device{DeviceType{firstTopic: topic}, id})
	return bus
}

func TestBus(t *testing.T) {
	relay := Device{deviceTypes[1], 5}
	bus := openTestBus(t, relay)
	if data, err := bus.Receive(10 * time.Millisecond); data != nil || err != nil {
		t.Errorf("got % X, %v", data, err)
	}
	for _, frame := range []struct{ topic, id uint16 }{{312, 6}, {302, 5}, {311, 5}, {312, 5}} {
		if err := sender(t, frame.topic, frame.id).Send(0, []byte{byte(frame.topic - 300), byte(frame.id)}); err != nil {
			t.Fatal(err)
		}
	}
	if data, err := bus.Receive(time.Second); string(data) != "\x0c\x05" || err != nil {
		t.Errorf("got % X, %v", data, err)
	}
	if data, err := bus.Receive(0); data != nil || err != nil {
		t.Errorf("got % X, %v", data, err)
	}
	bus.Close()
	if _, err := bus.Receive(time.Second); err == nil {
		t.Error("a closed bus works")
	}
	if err := bus.Send(0, nil); err == nil {
		t.Error("a closed bus works")
	}
}

func TestFindDevices(t *testing.T) {
	name := testInterface(t)
	go func() {
		time.Sleep(200 * time.Millisecond)
		for _, frame := range []struct{ topic, id uint16 }{{119, 65534}, {47, 5}, {119, 5}, {47, 5}, {118, 7}, {131, 8}, {1071, 9}} {
			sender(t, frame.topic, frame.id).Send(0, nil)
		}
	}()
	devices, err := FindDevices(name, time.Second)
	if err != nil || fmt.Sprint(devices) != "[sensor-controller 5 relay-controller 5 relay-controller 65534]" {
		t.Errorf("got %v, %v", devices, err)
	}
}

func TestMissingInterface(t *testing.T) {
	if _, err := OpenBus("nocan", Device{}); err == nil {
		t.Error("expected an error")
	}
	if _, err := FindDevices("nocan", time.Second); err == nil {
		t.Error("expected an error")
	}
}
