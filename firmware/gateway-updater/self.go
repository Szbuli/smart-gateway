package main

import (
	"log"
	"os"
	"path/filepath"
	"sync/atomic"

	paho "github.com/eclipse/paho.mqtt.golang"
)

const (
	helperName    = "gateway-updater-helper"
	helperCommand = "replace-updater"
)

type HelperDocker interface {
	HelperRuns() bool
	StartHelper() error
}

// SelfUpdater leaves the replacement to a helper container with the running version,
// because the updater stops when its own container is replaced.
type SelfUpdater struct {
	*Updater
	Helper HelperDocker
}

func (s *SelfUpdater) Run() Result {
	if s.Helper.HelperRuns() {
		return Result{State: stateHandedOver}
	}
	s.removeReplacedImages()
	if result := s.Prepare(); result.State != statePrepared {
		os.Remove(s.path(s.Files.new))
		return result
	}
	if err := s.Helper.StartHelper(); err != nil {
		os.Remove(s.path(s.Files.new))
		return failed("cannot start the helper", err)
	}
	return Result{State: stateHandedOver}
}

// The helper cannot remove them, because its own container uses one.
func (s *SelfUpdater) removeReplacedImages() {
	previous := s.path(s.Files.previous)
	if _, err := os.Stat(previous); err == nil {
		s.removeImages(s.Files.previous)
		os.Remove(previous)
	}
}

func replaceUpdater(dir string) error {
	docker, err := newComposeDocker(dir)
	if err != nil {
		return err
	}
	// stops this process as well, so it has to be the last step
	defer docker.RemoveHelper()

	checkTime, err := durationOr("CHECK_TIME", defaultCheckTime)
	if err != nil {
		return err
	}
	settings, err := readSettings(filepath.Join(dir, "resource-monitor", "settings.ini"))
	if err != nil {
		return err
	}
	mqtt := connectHelper(settings)
	updater := newUpdater(dir, updaterFiles, docker, checkTime)
	updater.Helper = &HelperChecks{Connected: mqtt.connected, Online: mqtt.updaterOnline.Load}

	result := updater.Install()
	log.Printf("gateway-updater %s: %s", result.State, result.Message)
	mqtt.report(selfUpdate, result)
	mqtt.client.Disconnect(500)
	os.Remove(updater.path(updater.Files.new))
	return nil
}

type helperClient struct {
	*mqttClient
	updaterOnline atomic.Bool
}

func connectHelper(settings Settings) *helperClient {
	h := &helperClient{mqttClient: &mqttClient{settings: settings, last: map[string][]byte{}}}
	h.client = paho.NewClient(h.options())
	h.client.Connect()
	return h
}

func (h *helperClient) options() *paho.ClientOptions {
	return h.connection("gateway-updater-helper-").
		SetOnConnectHandler(func(client paho.Client) {
			client.Subscribe(h.topic("status"), 1, h.onStatus)
			h.publishLast()
		})
}

func (h *helperClient) onStatus(_ paho.Client, message paho.Message) {
	h.updaterOnline.Store(string(message.Payload()) == "online")
}
