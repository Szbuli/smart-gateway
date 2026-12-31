package routing

import (
	"encoding/csv"
	"fmt"
	"os"
	"slices"
	"strings"
)

type Routes []Route

func ReadRoutes(file string) (Routes, error) {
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
		if routes.ByID(route.TopicID) != nil {
			return nil, fmt.Errorf("%s: %d is not unique", file, route.TopicID)
		}
		routes = append(routes, route)
	}
	return routes, nil
}

func (r Routes) ByID(id uint16) *Route {
	for i := range r {
		if r[i].TopicID == id {
			return &r[i]
		}
	}
	return nil
}

func (r Routes) ByTopic(topic string) (route *Route, deviceID string) {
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

func (r Routes) Subscriptions() []string {
	var topics []string
	for _, route := range r {
		if route.convertsValues() {
			topics = append(topics, strings.ReplaceAll(route.Topic, deviceIDVariable, "+"))
		}
	}
	return topics
}
