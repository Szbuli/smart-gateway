package config

import (
	"crypto/tls"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Settings struct {
	Host, Port, Username, Password, BaseTopic, DeviceName string

	BME280, INA219, Tamper bool

	TLSConfig *tls.Config
}

func (s Settings) Topic(name string) string {
	return s.BaseTopic + s.DeviceName + "/resource-monitor/" + name
}

func ReadSettings(file string) (Settings, error) {
	content, err := os.ReadFile(file)
	if err != nil {
		return Settings{}, err
	}
	values, err := parseINI(string(content))
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", file, err)
	}
	for _, key := range []string{"mqtt.host", "mqtt.port", "mqtt.basetopic", "rpi.devicename"} {
		if values[key] == "" {
			return Settings{}, fmt.Errorf("%s: %s is missing", file, key)
		}
	}
	for _, key := range []string{"mqtt.username", "mqtt.password"} {
		if _, found := values[key]; !found {
			return Settings{}, fmt.Errorf("%s: %s is missing", file, key)
		}
	}
	if _, err := strconv.ParseUint(values["mqtt.port"], 10, 16); err != nil {
		return Settings{}, fmt.Errorf("%s: mqtt.port: %w", file, err)
	}

	settings := Settings{
		Host:       values["mqtt.host"],
		Port:       values["mqtt.port"],
		Username:   values["mqtt.username"],
		Password:   values["mqtt.password"],
		BaseTopic:  values["mqtt.basetopic"],
		DeviceName: values["rpi.devicename"],
	}
	for key, enabled := range map[string]*bool{
		"sensors.bme280": &settings.BME280,
		"sensors.ina219": &settings.INA219,
		"sensors.tamper": &settings.Tamper,
	} {
		if *enabled, err = parseSwitch(values[key]); err != nil {
			return Settings{}, fmt.Errorf("%s: %s: %w", file, key, err)
		}
	}
	return settings, nil
}

func parseINI(content string) (map[string]string, error) {
	values := map[string]string{}
	section := ""
	for line := range strings.Lines(content) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(line, "[]")
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			return nil, fmt.Errorf("invalid line after the section %q", section)
		}
		key = strings.ToLower(strings.TrimSpace(key))
		values[section+"."+key] = strings.ReplaceAll(strings.TrimSpace(value), "%%", "%")
	}
	return values, nil
}

func parseSwitch(value string) (bool, error) {
	switch value {
	case "on":
		return true, nil
	case "off", "":
		return false, nil
	}
	return false, fmt.Errorf("%q is neither on nor off", value)
}
