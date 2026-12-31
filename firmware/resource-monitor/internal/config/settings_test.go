package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validSettings = `[mqtt]
host = broker
port = 8883
username = me
; comment
# comment
password = a=b%%c
baseTopic = smarthome/rpi/
[rpi]
deviceName = dev
[sensors]
bme280 = off
ina219 = on
tamper = on
`

func read(t *testing.T, content string) (Settings, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "settings.ini")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return ReadSettings(file)
}

func TestReadSettings(t *testing.T) {
	want := Settings{Host: "broker", Port: "8883", Username: "me", Password: "a=b%c",
		BaseTopic: "smarthome/rpi/", DeviceName: "dev", INA219: true, Tamper: true}
	for name, content := range map[string]string{
		"unix":    validSettings,
		"windows": strings.ReplaceAll(validSettings, "\n", "\r\n"),
	} {
		got, err := read(t, content)
		if err != nil || got != want {
			t.Errorf("%s: read %+v, %v", name, got, err)
		}
		if topic := got.Topic("core/load"); topic != "smarthome/rpi/dev/resource-monitor/core/load" {
			t.Errorf("topic is %s", topic)
		}
	}
}

func TestSensorsAreOffByDefault(t *testing.T) {
	content, _, _ := strings.Cut(validSettings, "[sensors]")
	settings, err := read(t, content)
	if err != nil || settings.BME280 || settings.INA219 || settings.Tamper {
		t.Errorf("read %+v, %v", settings, err)
	}
}

func TestAnonymousBroker(t *testing.T) {
	content := strings.NewReplacer("username = me", "username =", "password = a=b%%c", "password =").Replace(validSettings)
	if settings, err := read(t, content); err != nil || settings.Username != "" || settings.Password != "" {
		t.Errorf("read %+v, %v", settings, err)
	}
}

func TestInvalidSettings(t *testing.T) {
	for change, want := range map[string]string{
		"host = broker":               "mqtt.host is missing",
		"baseTopic = smarthome/rpi/":  "mqtt.basetopic is missing",
		"deviceName = dev":            "rpi.devicename is missing",
		"username = me|user = me":     "mqtt.username is missing",
		"password = a=b%%c":           "mqtt.password is missing",
		"[sensors]|[sensors":          "invalid line",
		"username = me|username":      "invalid line",
		"port = 8883|port = 88830":    "mqtt.port",
		"tamper = on|tamper = enable": `sensors.tamper: "enable" is neither on nor off`,
	} {
		old, replacement, _ := strings.Cut(change, "|")
		if _, err := read(t, strings.Replace(validSettings, old, replacement, 1)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", change, err)
		}
	}
	if _, err := ReadSettings("missing"); err == nil {
		t.Error("read a missing file")
	}
}
