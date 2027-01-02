package canota

import (
	"encoding/csv"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"
)

func TestParseDevice(t *testing.T) {
	device, err := ParseDevice("relay-controller", "65534")
	if err != nil || device.ID != 65534 || device.Type.ID != 2 || device.String() != "relay-controller 65534" {
		t.Errorf("got %v, %v", device, err)
	}
	for _, values := range [][2]string{{"gateway", "5"}, {"relay-controller", "0"}, {"relay-controller", "65535"}, {"relay-controller", "x"}} {
		if _, err := ParseDevice(values[0], values[1]); err == nil {
			t.Errorf("%v was accepted", values)
		}
	}
}

func TestTopicsMatchTheGateway(t *testing.T) {
	file, err := os.Open("../../../mqtt-gateway/config.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	converters := map[string]string{}
	for _, row := range rows {
		converters[row[0]] = row[2]
	}
	for _, deviceType := range deviceTypes {
		if converter := converters[fmt.Sprint(deviceType.heartbeatTopic)]; converter != "heartbeat" {
			t.Errorf("%s: the heartbeat topic is %q", deviceType.Name, converter)
		}
		for topic := range uint16(3) {
			id := strconv.Itoa(int(deviceType.firstTopic + topic))
			if converters[id] != "ignore" {
				t.Errorf("topic %s is %q", id, converters[id])
			}
		}
	}
}

func TestDevicesAreSorted(t *testing.T) {
	sensor, relay := deviceTypes[0], deviceTypes[1]
	devices := sortedDevices(map[Device]bool{{relay, 1}: true, {sensor, 7}: true, {sensor, 5}: true})
	if fmt.Sprint(devices) != "[sensor-controller 5 sensor-controller 7 relay-controller 1]" {
		t.Errorf("got %v", devices)
	}
}

func TestSystemClock(t *testing.T) {
	clock := SystemClock{}
	start := clock.Now()
	clock.Sleep(time.Millisecond)
	if !clock.Now().After(start) {
		t.Error("the clock does not move")
	}
}
