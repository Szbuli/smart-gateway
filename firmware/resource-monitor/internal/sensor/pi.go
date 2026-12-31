package sensor

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type piSensor struct {
	name     string
	quantity Quantity
	read     func() (float64, error)
}

func (s piSensor) Name() string { return s.name }

func (s piSensor) Quantities() []Quantity { return []Quantity{s.quantity} }

func (s piSensor) Read() ([]float64, error) {
	value, err := s.read()
	if err != nil {
		return nil, err
	}
	return []float64{value}, nil
}

func NewCoreTemperature() Sensor {
	return coreTemperature("/sys/class/thermal/thermal_zone0/temp")
}

func coreTemperature(file string) Sensor {
	return piSensor{
		"core-temperature",
		Quantity{ID: "coreTemperature", Topic: "core/temperature", Unit: "°C", DeviceClass: "temperature", Smoothed: true},
		func() (float64, error) {
			milliCelsius, err := readNumber(file, 0)
			return milliCelsius / 1000, err
		},
	}
}

func NewCoreLoad() Sensor {
	return coreLoad("/proc/loadavg")
}

func coreLoad(file string) Sensor {
	return piSensor{
		"core-load",
		Quantity{ID: "averageLoad", Topic: "core/load", Unit: "%"},
		func() (float64, error) {
			fiveMinutes, err := readNumber(file, 1)
			return fiveMinutes * 100, err
		},
	}
}

func NewDiskUsage() Sensor {
	return piSensor{
		"disk-usage",
		Quantity{ID: "diskUsage", Topic: "core/disk/usage", Unit: "%", Smoothed: true},
		func() (float64, error) { return diskUsage("/") },
	}
}

func readNumber(file string, column int) (float64, error) {
	content, err := os.ReadFile(file)
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(content))
	if len(fields) <= column {
		return 0, fmt.Errorf("%s has unexpected content", file)
	}
	return strconv.ParseFloat(fields[column], 64)
}

func usedPercent(blocks, free, available uint64) float64 {
	used := blocks - free
	return float64(used) / float64(used+available) * 100
}
