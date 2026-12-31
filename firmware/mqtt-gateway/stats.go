package main

import (
	"fmt"
	"log"
	"sync/atomic"
	"time"
)

const (
	statsInterval  = 2 * time.Minute
	statsSmoothing = 0.2
)

type Counter struct {
	atomic.Int64

	perHour float64
}

func (c *Counter) updatePerHour() float64 {
	current := float64(c.Swap(0)) * float64(time.Hour/statsInterval)
	c.perHour = current*statsSmoothing + c.perHour*(1-statsSmoothing)
	return c.perHour
}

type Stats struct {
	canErrors, mqttErrors, processErrors, processed Counter
}

var publishedStats = []struct {
	name    string
	counter func(*Stats) *Counter
}{
	{"can-error", func(s *Stats) *Counter { return &s.canErrors }},
	{"mqtt-error", func(s *Stats) *Counter { return &s.mqttErrors }},
	{"process-error", func(s *Stats) *Counter { return &s.processErrors }},
	{"processed", func(s *Stats) *Counter { return &s.processed }},
}

func (s *Stats) recordCANError(err error) {
	log.Printf("CAN error: %v", err)
	s.canErrors.Add(1)
}

func (s *Stats) recordMQTTError(action string, err error) {
	log.Printf("mqtt %s: %v", action, err)
	s.mqttErrors.Add(1)
}

func (s *Stats) run(mqtt Publisher, settings Settings, ticks <-chan time.Time) {
	for range ticks {
		s.publish(mqtt, settings)
	}
}

func (s *Stats) publish(mqtt Publisher, settings Settings) {
	for _, stat := range publishedStats {
		perHour := stat.counter(s).updatePerHour()
		mqtt.publish(settings.topic("stats/"+stat.name), fmt.Appendf(nil, "%.2f", perHour), false)
	}
}
