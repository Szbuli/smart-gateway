package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

const (
	deviceIDVariable = "${deviceId}"
	sensorIDVariable = "${sensorId}"
	noDeviceID       = "0"
	heartbeat        = "heartbeat"
	configPrefix     = "config/"
)

type Route struct {
	topicID   uint16
	topic     string
	converter string
	retain    bool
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
		route, err := parseRoute(record)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if routes.byID(route.topicID) != nil {
			return nil, fmt.Errorf("%s: %d is not unique", file, route.topicID)
		}
		routes = append(routes, route)
	}
	return routes, nil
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
	route := Route{topicID: uint16(id), topic: record[1], converter: record[2], retain: retain}
	if !route.hasKnownConverter() {
		return Route{}, fmt.Errorf("unknown converter %s", route.converter)
	}
	return route, nil
}

func (r Route) hasKnownConverter() bool {
	if entityType, found := strings.CutPrefix(r.converter, configPrefix); found {
		return slices.Contains(entityTypes, entityType)
	}
	return r.converter == heartbeat || r.convertsValues()
}

func (r Route) convertsValues() bool {
	_, found := converters[r.converter]
	return found
}

func (r Route) topicFor(deviceID uint16) string {
	return strings.ReplaceAll(r.topic, deviceIDVariable, strconv.Itoa(int(deviceID)))
}

func (r Route) deviceIDFrom(topic string) (deviceID string, ok bool) {
	prefix, suffix, found := strings.Cut(r.topic, deviceIDVariable)
	if !found {
		return noDeviceID, topic == r.topic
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
		if r[i].topicID == id {
			return &r[i]
		}
	}
	return nil
}

func (r Routes) byTopic(topic string) (route *Route, deviceID string) {
	for i := range r {
		if !r[i].convertsValues() {
			continue
		}
		if id, ok := r[i].deviceIDFrom(topic); ok {
			return &r[i], id
		}
	}
	return nil, ""
}

func (r Routes) subscriptions() []string {
	var topics []string
	for _, route := range r {
		if route.convertsValues() {
			topics = append(topics, strings.ReplaceAll(route.topic, deviceIDVariable, "+"))
		}
	}
	return topics
}
