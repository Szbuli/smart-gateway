package main

import (
	_ "embed"
	"log"
	"math/rand/v2"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"
)

//go:embed VERSION
var versionFile string

const (
	gatewayDir     = "/gateway"
	defaultURL     = "https://raw.githubusercontent.com/Szbuli/smart-gateway/master/firmware/docker-compose.yaml"
	updateHour     = 3
	maxRandomDelay = 30 * time.Minute
)

func main() {
	version := strings.TrimSpace(versionFile)
	log.Printf("gateway-updater %s", version)

	settings, err := readSettings(filepath.Join(gatewayDir, "resource-monitor", "settings.ini"))
	if err != nil {
		log.Fatal(err)
	}
	docker, err := newComposeDocker(gatewayDir)
	if err != nil {
		log.Fatal(err)
	}
	mqtt := connectMQTT(settings, version)

	updater := &Updater{
		Dir:             gatewayDir,
		URL:             envOr("COMPOSE_URL", defaultURL),
		Docker:          docker,
		BrokerReachable: mqtt.connected,
		CheckTime:       durationOr("CHECK_TIME", 3*time.Minute),
		Sleep:           time.Sleep,
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)

	for {
		next := nextUpdate(time.Now(), rand.N(maxRandomDelay))
		log.Printf("next update at %s", next.Format(time.DateTime))

		select {
		case s := <-signals:
			if s != syscall.SIGHUP {
				mqtt.close()
				return
			}
		case <-time.After(time.Until(next)):
		}

		result := updater.Run()
		log.Printf("%s: %s", result.State, result.Message)
		mqtt.report(result)
	}
}

func nextUpdate(now time.Time, delay time.Duration) time.Time {
	next := time.Date(now.Year(), now.Month(), now.Day(), updateHour, 0, 0, 0, now.Location()).Add(delay)
	if !next.After(now) {
		next = time.Date(now.Year(), now.Month(), now.Day()+1, updateHour, 0, 0, 0, now.Location()).Add(delay)
	}
	return next
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func durationOr(name string, fallback time.Duration) time.Duration {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		log.Fatalf("%s: %v", name, err)
	}
	return duration
}
