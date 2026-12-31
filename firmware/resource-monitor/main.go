package main

import (
	"context"
	_ "embed"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/config"
	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/monitor"
	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/mqtt"
	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/sensor"
)

//go:embed VERSION
var versionFile string

const settingsFile = "./settings.ini"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, settingsFile); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, settingsFile string) error {
	version := strings.TrimSpace(versionFile)
	log.Printf("resource-monitor %s", version)

	settings, err := config.ReadSettings(settingsFile)
	if err != nil {
		return err
	}

	connections := make(chan string, 1)
	tamperStates := make(chan sensor.TamperState)
	client := mqtt.Connect(ctx, settings, func(address string) { connections <- address })
	enabled, disabled := splitSensors(settings)
	service := &monitor.Monitor{
		Settings:     settings,
		Version:      version,
		MQTT:         client,
		Sensors:      enabled,
		Disabled:     disabled,
		Connections:  connections,
		TamperStates: tamperStates,
	}
	if settings.Tamper {
		go sensor.NewTamper().Watch(ctx, tamperStates)
	}
	service.Run(ctx)
	client.WaitUntilClosed()
	return nil
}

func splitSensors(settings config.Settings) (enabled, disabled []sensor.Sensor) {
	enabled = []sensor.Sensor{sensor.NewCoreTemperature(), sensor.NewCoreLoad(), sensor.NewDiskUsage()}
	for _, optional := range []struct {
		enabled bool
		sensor  sensor.Sensor
	}{
		{settings.BME280, sensor.NewBME280()},
		{settings.INA219, sensor.NewINA219()},
	} {
		if optional.enabled {
			enabled = append(enabled, optional.sensor)
		} else {
			disabled = append(disabled, optional.sensor)
		}
	}
	return enabled, disabled
}
