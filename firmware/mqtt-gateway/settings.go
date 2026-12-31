package main

import (
	"crypto/tls"
	"fmt"
	"os"
	"strconv"
)

type Settings struct {
	host, port, username, password, baseTopic, gatewayName string

	tlsConfig *tls.Config
}

func (s Settings) topic(name string) string {
	return s.baseTopic + "/" + s.gatewayName + "/mqtt-gateway/" + name
}

func readSettings(file string) (Settings, error) {
	content, err := os.ReadFile(file)
	if err != nil {
		return Settings{}, err
	}
	values, err := parseJavaProperties(decodeLatin1(content))
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", file, err)
	}
	for _, key := range []string{"host", "port", "mqttBaseTopic", "gatewayName"} {
		if values[key] == "" {
			return Settings{}, fmt.Errorf("%s: %s is missing", file, key)
		}
	}
	if _, err := strconv.ParseUint(values["port"], 10, 16); err != nil {
		return Settings{}, fmt.Errorf("%s: port: %w", file, err)
	}
	return Settings{
		host:        values["host"],
		port:        values["port"],
		username:    values["username"],
		password:    values["password"],
		baseTopic:   values["mqttBaseTopic"],
		gatewayName: values["gatewayName"],
	}, nil
}

func decodeLatin1(content []byte) string {
	runes := make([]rune, len(content))
	for i, b := range content {
		runes[i] = rune(b)
	}
	return string(runes)
}
