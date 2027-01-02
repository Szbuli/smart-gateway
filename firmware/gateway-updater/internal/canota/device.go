package canota

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"
)

type DeviceType struct {
	Name           string
	ID             uint8
	heartbeatTopic uint16
	firstTopic     uint16
}

// Devices of different types can have the same device ID, so each type has its own topic IDs.
var deviceTypes = []DeviceType{
	{Name: "sensor-controller", ID: 1, heartbeatTopic: 47, firstTopic: 300},
	{Name: "relay-controller", ID: 2, heartbeatTopic: 119, firstTopic: 310},
}

func TypeByName(name string) (DeviceType, error) {
	index := slices.IndexFunc(deviceTypes, func(t DeviceType) bool { return t.Name == name })
	if index < 0 {
		return DeviceType{}, fmt.Errorf("unknown type of device: %s", name)
	}
	return deviceTypes[index], nil
}

type Device struct {
	Type DeviceType
	ID   uint16
}

func ParseDevice(typeName, id string) (Device, error) {
	deviceType, err := TypeByName(typeName)
	if err != nil {
		return Device{}, err
	}
	number, err := strconv.ParseUint(id, 10, 16)
	if err != nil || number == 0 || number == 65535 {
		return Device{}, fmt.Errorf("the device ID must be from 1 to 65534: %s", id)
	}
	return Device{deviceType, uint16(number)}, nil
}

func (d Device) String() string {
	return fmt.Sprintf("%s %d", d.Type.Name, d.ID)
}

func sortedDevices(devices map[Device]bool) []Device {
	return slices.SortedFunc(maps.Keys(devices), func(a, b Device) int {
		return cmp.Or(cmp.Compare(a.Type.ID, b.Type.ID), cmp.Compare(a.ID, b.ID))
	})
}

type SystemClock struct{}

func (SystemClock) Now() time.Time        { return time.Now() }
func (SystemClock) Sleep(d time.Duration) { time.Sleep(d) }
