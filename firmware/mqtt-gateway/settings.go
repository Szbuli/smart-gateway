package main

import (
	"crypto/tls"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf16"
)

type Settings struct {
	Host, Port, Username, Password, BaseTopic, GatewayName string

	tlsConfig *tls.Config
}

func (s Settings) topic(name string) string {
	return s.BaseTopic + "/" + s.GatewayName + "/mqtt-gateway/" + name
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

const propertySpace = " \t\f"

var errMalformedEscape = errors.New(`malformed \u escape`)

func parseJavaProperties(content string) (map[string]string, error) {
	values := map[string]string{}
	lines := strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(content), "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimLeft(lines[i], propertySpace)
		if line == "" || line[0] == '#' || line[0] == '!' {
			continue
		}
		for continues(line) {
			line = line[:len(line)-1]
			if i++; i == len(lines) {
				break
			}
			line += strings.TrimLeft(lines[i], propertySpace)
		}

		end := 0
		for end < len(line) && !strings.ContainsRune("=:"+propertySpace, rune(line[end])) {
			if line[end] == '\\' {
				end++
			}
			end++
		}
		end = min(end, len(line))
		value := strings.TrimLeft(line[end:], propertySpace)
		if value != "" && (value[0] == '=' || value[0] == ':') {
			value = strings.TrimLeft(value[1:], propertySpace)
		}

		key, err := unescapeProperty(line[:end])
		if err != nil {
			return nil, err
		}
		if values[key], err = unescapeProperty(value); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
	}
	return values, nil
}

func continues(line string) bool {
	backslashes := len(line) - len(strings.TrimRight(line, `\`))
	return backslashes%2 == 1
}

func unescapeProperty(s string) (string, error) {
	var units []uint16
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		if runes[i] != '\\' || i+1 == len(runes) {
			units = append(units, uint16(runes[i]))
			continue
		}
		i++
		switch runes[i] {
		case 't':
			units = append(units, '\t')
		case 'n':
			units = append(units, '\n')
		case 'r':
			units = append(units, '\r')
		case 'f':
			units = append(units, '\f')
		case 'u':
			if i+4 >= len(runes) {
				return "", errMalformedEscape
			}
			unit, err := strconv.ParseUint(string(runes[i+1:i+5]), 16, 16)
			if err != nil {
				return "", errMalformedEscape
			}
			units = append(units, uint16(unit))
			i += 4
		default:
			units = append(units, uint16(runes[i]))
		}
	}
	return string(utf16.Decode(units)), nil
}
