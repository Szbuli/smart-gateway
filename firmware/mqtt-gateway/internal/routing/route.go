package routing

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	SwitchEntity       = "switch"
	BinarySensorEntity = "binary_sensor"
	ConnectivityEntity = "connectivity_status"
	SensorEntity       = "sensor"
	NumberEntity       = "number"

	deviceIDVariable = "${deviceId}"
	sensorIDVariable = "${sensorId}"
	noDeviceID       = "0"
	heartbeat        = "heartbeat"
	ignore           = "ignore"
	configPrefix     = "config/"
)

var (
	entityTypes = []string{SwitchEntity, BinarySensorEntity, ConnectivityEntity, SensorEntity, NumberEntity}

	errNoValues = errors.New("the topic has no values to convert")
)

type Route struct {
	TopicID   uint16
	Topic     string
	Converter string
	Retain    bool
}

func parseRoute(record []string) (Route, error) {
	id, err := strconv.ParseUint(record[0], 10, 13)
	if err != nil {
		return Route{}, err
	}
	retain, err := strconv.ParseBool(record[3])
	if err != nil {
		return Route{}, err
	}
	route := Route{TopicID: uint16(id), Topic: record[1], Converter: record[2], Retain: retain}
	if !route.hasKnownConverter() {
		return Route{}, fmt.Errorf("unknown converter %s", route.Converter)
	}
	return route, nil
}

func (r Route) hasKnownConverter() bool {
	if entityType, found := r.EntityType(); found {
		return slices.Contains(entityTypes, entityType)
	}
	return r.IsHeartbeat() || r.IsIgnored() || r.convertsValues()
}

func (r Route) IsHeartbeat() bool {
	return r.Converter == heartbeat
}

func (r Route) IsIgnored() bool {
	return r.Converter == ignore
}

func (r Route) EntityType() (entityType string, found bool) {
	return strings.CutPrefix(r.Converter, configPrefix)
}

func (r Route) convertsValues() bool {
	_, found := converters[r.Converter]
	return found
}

func (r Route) ToMQTT(data []byte) (string, error) {
	converter, found := converters[r.Converter]
	if !found {
		return "", errNoValues
	}
	if len(data) < converter.size {
		return "", fmt.Errorf("%d bytes are not enough for %s", len(data), r.Converter)
	}
	return converter.toMQTT(data), nil
}

func (r Route) ToCAN(payload string) ([]byte, error) {
	converter, found := converters[r.Converter]
	if !found {
		return nil, errNoValues
	}
	return converter.toCAN(payload)
}

func (r Route) MaxNumber() int64 {
	return converters[r.Converter].max
}

func (r Route) TopicFor(deviceID uint16) string {
	return strings.ReplaceAll(r.Topic, deviceIDVariable, strconv.Itoa(int(deviceID)))
}

func (r Route) EntityTopicFor(deviceID, sensorID uint16) string {
	return strings.ReplaceAll(r.TopicFor(deviceID), sensorIDVariable, strconv.Itoa(int(sensorID)))
}

func (r Route) deviceIDFrom(topic string) (deviceID string, ok bool) {
	prefix, suffix, found := strings.Cut(r.Topic, deviceIDVariable)
	if !found {
		return noDeviceID, topic == r.Topic
	}
	rest, ok := strings.CutPrefix(topic, prefix)
	if !ok {
		return "", false
	}
	deviceID, ok = strings.CutSuffix(rest, suffix)
	return deviceID, ok && !strings.Contains(deviceID, "/")
}
