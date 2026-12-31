package gateway

import (
	"fmt"
	"log"
	"sync/atomic"
	"time"

	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/config"
)

const (
	StatsInterval  = 2 * time.Minute
	statsSmoothing = 0.2
)

type counter struct {
	atomic.Int64

	perHour float64
}

func (c *counter) updatePerHour() float64 {
	current := float64(c.Swap(0)) * float64(time.Hour/StatsInterval)
	c.perHour = current*statsSmoothing + c.perHour*(1-statsSmoothing)
	return c.perHour
}

type Stats struct {
	canErrors, mqttErrors, processErrors, processed counter
}

var publishedStats = []struct {
	name    string
	counter func(*Stats) *counter
}{
	{"can-error", func(s *Stats) *counter { return &s.canErrors }},
	{"mqtt-error", func(s *Stats) *counter { return &s.mqttErrors }},
	{"process-error", func(s *Stats) *counter { return &s.processErrors }},
	{"processed", func(s *Stats) *counter { return &s.processed }},
}

func (s *Stats) RecordCANError(err error) {
	log.Printf("CAN error: %v", err)
	s.canErrors.Add(1)
}

func (s *Stats) RecordMQTTError(action string, err error) {
	log.Printf("mqtt %s: %v", action, err)
	s.mqttErrors.Add(1)
}

func (s *Stats) Run(publisher Publisher, settings config.Settings, ticks <-chan time.Time) {
	for range ticks {
		s.publish(publisher, settings)
	}
}

func (s *Stats) publish(publisher Publisher, settings config.Settings) {
	for _, stat := range publishedStats {
		perHour := stat.counter(s).updatePerHour()
		publisher.Publish(settings.Topic("stats/"+stat.name), fmt.Appendf(nil, "%.2f", perHour), false)
	}
}
