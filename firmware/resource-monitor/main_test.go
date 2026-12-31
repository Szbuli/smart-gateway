package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/config"
	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/sensor"
)

func TestRun(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.ini")
	if err := run(t.Context(), file); err == nil {
		t.Error("started without settings")
	}

	content := "[mqtt]\nhost = 127.0.0.1\nport = 1\nusername =\npassword =\nbaseTopic = test/\n[rpi]\ndeviceName = dev\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := run(ctx, file); err != nil {
		t.Error(err)
	}
}

func names(sensors []sensor.Sensor) string {
	var names []string
	for _, source := range sensors {
		names = append(names, source.Name())
	}
	return strings.Join(names, " ")
}

func TestSplitSensors(t *testing.T) {
	const pi = "core-temperature core-load disk-usage"
	for _, test := range []struct {
		settings          config.Settings
		enabled, disabled string
	}{
		{config.Settings{}, pi, "bme280 ina219"},
		{config.Settings{BME280: true}, pi + " bme280", "ina219"},
		{config.Settings{BME280: true, INA219: true}, pi + " bme280 ina219", ""},
	} {
		enabled, disabled := splitSensors(test.settings)
		if names(enabled) != test.enabled || names(disabled) != test.disabled {
			t.Errorf("%+v: enabled %s, disabled %s", test.settings, names(enabled), names(disabled))
		}
	}
}
