package main

import (
	"fmt"
	"sync/atomic"
	"time"
)

const (
	statsInterval  = 2 * time.Minute
	statsSmoothing = 0.2
)

var statNames = []string{"can-error", "mqtt-error", "process-error", "processed"}

type Stats struct {
	canErrors, mqttErrors, processErrors, processed atomic.Int64

	perHour [4]float64
}

func (s *Stats) run(mqtt Publisher, settings Settings, ticks <-chan time.Time) {
	for range ticks {
		s.publish(mqtt, settings)
	}
}

func (s *Stats) publish(mqtt Publisher, settings Settings) {
	for i, counter := range []*atomic.Int64{&s.canErrors, &s.mqttErrors, &s.processErrors, &s.processed} {
		current := float64(counter.Swap(0)) * float64(time.Hour/statsInterval)
		s.perHour[i] = current*statsSmoothing + s.perHour[i]*(1-statsSmoothing)
		mqtt.Publish(settings.topic("stats/"+statNames[i]), fmt.Appendf(nil, "%.2f", s.perHour[i]), false)
	}
}
