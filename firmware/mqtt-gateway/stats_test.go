package main

import (
	"testing"
	"time"
)

func TestStats(t *testing.T) {
	mqtt := &recorder{}
	settings := Settings{baseTopic: "smarthome/rpi", gatewayName: "dev"}
	stats := &Stats{}
	stats.processed.Add(10)
	ticks := make(chan time.Time, 2)
	ticks <- time.Time{}
	ticks <- time.Time{}
	close(ticks)
	stats.run(mqtt, settings, ticks)
	for i, want := range []string{"60.00", "48.00"} {
		got := mqtt.messages[4*i+3]
		if got.topic != "smarthome/rpi/dev/mqtt-gateway/stats/processed" || string(got.payload) != want || got.retain {
			t.Errorf("got %s %s, want %s", got.topic, got.payload, want)
		}
	}
}
