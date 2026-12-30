package main

import (
	"fmt"
	"os"
	"strings"
)

type Settings struct {
	Host, Port, Username, Password, BaseTopic, DeviceName string
}

func readSettings(file string) (Settings, error) {
	content, err := os.ReadFile(file)
	if err != nil {
		return Settings{}, err
	}
	values := map[string]string{}
	section := ""
	for line := range strings.Lines(string(content)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(line, "[]")
			continue
		}
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if key, value, found := strings.Cut(line, "="); found {
			value = strings.ReplaceAll(strings.TrimSpace(value), "%%", "%")
			values[section+"."+strings.ToLower(strings.TrimSpace(key))] = value
		}
	}
	for _, key := range []string{"mqtt.host", "mqtt.port", "mqtt.basetopic", "rpi.devicename"} {
		if values[key] == "" {
			return Settings{}, fmt.Errorf("%s: %s is missing", file, key)
		}
	}
	return Settings{
		Host:       values["mqtt.host"],
		Port:       values["mqtt.port"],
		Username:   values["mqtt.username"],
		Password:   values["mqtt.password"],
		BaseTopic:  values["mqtt.basetopic"],
		DeviceName: values["rpi.devicename"],
	}, nil
}
