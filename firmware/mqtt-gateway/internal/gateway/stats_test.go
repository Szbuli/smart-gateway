package gateway

import (
	"errors"
	"testing"
	"time"

	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/config"
)

func TestStats(t *testing.T) {
	mqtt := &recorder{}
	settings := config.Settings{BaseTopic: "smarthome/rpi", GatewayName: "dev"}
	stats := &Stats{}
	stats.processed.Add(10)
	ticks := make(chan time.Time, 2)
	ticks <- time.Time{}
	ticks <- time.Time{}
	close(ticks)
	stats.Run(mqtt, settings, ticks)
	for i, want := range []string{"60.00", "48.00"} {
		got := mqtt.messages[4*i+3]
		if got.topic != "smarthome/rpi/dev/mqtt-gateway/stats/processed" || string(got.payload) != want || got.retain {
			t.Errorf("got %s %s, want %s", got.topic, got.payload, want)
		}
	}
}

func TestErrorsAreCountedSeparately(t *testing.T) {
	stats := &Stats{}
	stats.RecordCANError(errors.New("network is down"))
	stats.RecordMQTTError("subscribe", errors.New("not authorized"))
	stats.RecordMQTTError("publish", errors.New("not authorized"))
	if can, mqtt := stats.canErrors.Load(), stats.mqttErrors.Load(); can != 1 || mqtt != 2 {
		t.Errorf("%d CAN and %d MQTT errors were counted", can, mqtt)
	}
}
