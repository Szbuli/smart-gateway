package config

import (
	"crypto/tls"
	"fmt"
	"os"
	"strconv"
)

type Settings struct {
	Host, Port, Username, Password, BaseTopic, GatewayName string

	TLSConfig *tls.Config
}

func (s Settings) Topic(name string) string {
	return s.BaseTopic + "/" + s.GatewayName + "/mqtt-gateway/" + name
}

func ReadSettings(file string) (Settings, error) {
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
		Host:        values["host"],
		Port:        values["port"],
		Username:    values["username"],
		Password:    values["password"],
		BaseTopic:   values["mqttBaseTopic"],
		GatewayName: values["gatewayName"],
	}, nil
}

func decodeLatin1(content []byte) string {
	runes := make([]rune, len(content))
	for i, b := range content {
		runes[i] = rune(b)
	}
	return string(runes)
}
