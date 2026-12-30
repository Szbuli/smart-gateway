package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

const (
	deviceIDVariable = "${deviceId}"
	sensorIDVariable = "${sensorId}"
	heartbeat        = "heartbeat"
	configPrefix     = "config/"
)

type Route struct {
	TopicID   uint16
	Topic     string
	Converter string
	Retain    bool
}

type Routes []Route

func readRoutes(file string) (Routes, error) {
	in, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	records, err := csv.NewReader(in).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	header := []string{"can-id", "mqtt-topic", "converter", "retain"}
	if len(records) == 0 || !slices.Equal(records[0], header) {
		return nil, fmt.Errorf("%s: the header is not %s", file, strings.Join(header, ","))
	}

	var routes Routes
	for _, record := range records[1:] {
		id, err := strconv.ParseUint(record[0], 10, 13)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		retain, err := strconv.ParseBool(record[3])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		route := Route{TopicID: uint16(id), Topic: record[1], Converter: record[2], Retain: retain}
		if !route.known() {
			return nil, fmt.Errorf("%s: unknown converter %s", file, route.Converter)
		}
		if routes.byID(route.TopicID) != nil {
			return nil, fmt.Errorf("%s: %d is not unique", file, id)
		}
		routes = append(routes, route)
	}
	return routes, nil
}

func (r Route) known() bool {
	if entityType, found := strings.CutPrefix(r.Converter, configPrefix); found {
		return slices.Contains(entityTypes, entityType)
	}
	_, found := converters[r.Converter]
	return found || r.Converter == heartbeat
}

func (r Route) topicFor(deviceID uint16) string {
	return strings.ReplaceAll(r.Topic, deviceIDVariable, strconv.Itoa(int(deviceID)))
}

func (r Route) matches(topic string) (deviceID string, ok bool) {
	prefix, suffix, found := strings.Cut(r.Topic, deviceIDVariable)
	if !found {
		return "0", topic == r.Topic
	}
	rest, ok := strings.CutPrefix(topic, prefix)
	if !ok {
		return "", false
	}
	deviceID, ok = strings.CutSuffix(rest, suffix)
	return deviceID, ok && !strings.Contains(deviceID, "/")
}

func (r Routes) byID(id uint16) *Route {
	for i := range r {
		if r[i].TopicID == id {
			return &r[i]
		}
	}
	return nil
}

func (r Routes) byTopic(topic string) (route *Route, deviceID string) {
	for i := range r {
		if _, convertible := converters[r[i].Converter]; !convertible {
			continue
		}
		if id, ok := r[i].matches(topic); ok {
			return &r[i], id
		}
	}
	return nil, ""
}

func (r Routes) subscriptions() []string {
	var topics []string
	for _, route := range r {
		if _, convertible := converters[route.Converter]; convertible {
			topics = append(topics, strings.ReplaceAll(route.Topic, deviceIDVariable, "+"))
		}
	}
	return topics
}

type DeviceType struct {
	ID           uint8  `json:"deviceTypeId"`
	Model        string `json:"model"`
	Manufacturer string `json:"manufacturer"`
}

func readDeviceTypes(file string) (map[uint8]DeviceType, error) {
	content, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var list []DeviceType
	if err := json.Unmarshal(content, &list); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	types := map[uint8]DeviceType{}
	for _, deviceType := range list {
		types[deviceType.ID] = deviceType
	}
	return types, nil
}
