package main

import (
	_ "embed"
	"fmt"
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
	defaultURL     = "https://raw.githubusercontent.com/Szbuli/smarthome/master/firmware"
	updateHour     = 3
	maxRandomDelay = 30 * time.Minute

	defaultCheckTime = 3 * time.Minute
)

func main() {
	if len(os.Args) > 1 {
		if err := runCommand(gatewayDir, os.Args[1:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	if err := serve(gatewayDir, signals); err != nil {
		log.Fatal(err)
	}
}

func runCommand(dir string, args []string) error {
	switch args[0] {
	case "can":
		return newDeviceUpdater(dir).command(args[1:], os.Stdout)
	case helperCommand:
		return replaceUpdater(dir)
	}
	return errUsage
}

func serve(dir string, signals <-chan os.Signal) error {
	version := strings.TrimSpace(versionFile)
	log.Printf("gateway-updater %s", version)

	settings, err := readSettings(filepath.Join(dir, "resource-monitor", "settings.ini"))
	if err != nil {
		return err
	}
	checkTime, err := durationOr("CHECK_TIME", defaultCheckTime)
	if err != nil {
		return err
	}
	docker, err := newComposeDocker(dir)
	if err != nil {
		return err
	}
	mqtt := connectMQTT(settings, version)

	services := newUpdater(dir, serviceFiles, docker, checkTime)
	self := &SelfUpdater{newUpdater(dir, updaterFiles, docker, checkTime), docker}
	devices := newDeviceUpdater(dir)

	for {
		next := nextUpdate(time.Now(), rand.N(maxRandomDelay))
		log.Printf("next update at %s", next.Format(time.DateTime))

		select {
		case s := <-signals:
			if s != syscall.SIGHUP {
				mqtt.close()
				return nil
			}
		case <-time.After(time.Until(next)):
		}

		result := services.Run()
		log.Printf("%s: %s", result.State, result.Message)
		mqtt.report(gatewayUpdate, result)
		if result.State == StateCurrent || result.State == StateUpdated {
			result = devices.Run()
			log.Printf("CAN devices %s: %s", result.State, result.Message)
			mqtt.report(deviceUpdate, result)
		}

		result = self.Run()
		if result.State == stateHandedOver {
			log.Print("the helper replaces gateway-updater")
			mqtt.forget(selfUpdate)
			continue
		}
		log.Printf("gateway-updater %s: %s", result.State, result.Message)
		mqtt.report(selfUpdate, result)
	}
}

func newUpdater(dir string, files composeFiles, docker Docker, checkTime time.Duration) *Updater {
	return &Updater{
		Dir:       dir,
		Files:     files,
		URL:       envOr("SOURCE_URL", defaultURL) + "/" + files.current,
		Docker:    docker,
		CheckTime: checkTime,
		Sleep:     time.Sleep,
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

func durationOr(name string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	return duration, nil
}
