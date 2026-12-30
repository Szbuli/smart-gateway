package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	StateCurrent    = "current"
	StateUpdated    = "updated"
	StateRolledBack = "rolled back"
	StateFailed     = "failed"
)

const (
	currentFile  = "docker-compose.yaml"
	newFile      = "docker-compose.new.yaml"
	previousFile = "docker-compose.previous.yaml"
	rejectedFile = "docker-compose.rejected"
)

var connectedMessages = map[string]string{
	"resource-monitor": "Connected with result code 0",
	"mqtt-gateway":     "connected to mqtt",
}

type Result struct {
	State   string
	Message string
}

type Docker interface {
	Validate(file string) error
	Pull(file string) error
	Up(file string) error
	Services(file string) ([]string, error)
	ContainerID(file, service string) (string, error)
	Running(id string) (running bool, restarts int, err error)
	Logs(id string) (string, error)
}

type Updater struct {
	Dir             string
	URL             string
	Docker          Docker
	BrokerReachable func() bool
	CheckTime       time.Duration
	Sleep           func(time.Duration)
}

func (u *Updater) Run() Result {
	defer os.Remove(u.path(newFile))

	if _, err := os.Stat(u.path(".env")); err != nil {
		return failed(".env is missing", err)
	}
	current, err := os.ReadFile(u.path(currentFile))
	if err != nil {
		return failed("cannot read the compose file", err)
	}
	latest, err := u.download()
	if err != nil {
		return failed("cannot download the compose file", err)
	}
	if bytes.Equal(latest, current) {
		return Result{StateCurrent, "nothing to update"}
	}
	hash := sha256.Sum256(latest)
	latestHash := hex.EncodeToString(hash[:])
	if rejected, _ := os.ReadFile(u.path(rejectedFile)); string(rejected) == latestHash {
		return Result{StateRolledBack, "the version on master failed here before"}
	}

	if err := os.WriteFile(u.path(newFile), latest, 0o644); err != nil {
		return failed("cannot save the compose file", err)
	}
	if err := u.Docker.Validate(newFile); err != nil {
		return failed("the compose file is not valid", err)
	}
	if !u.BrokerReachable() {
		return failed("the broker is not reachable, trying again next time", nil)
	}
	if err := u.Docker.Pull(newFile); err != nil {
		return failed("cannot download the images", err)
	}
	before, err := u.containers(newFile)
	if err != nil {
		return failed("cannot list the containers", err)
	}
	if err := os.WriteFile(u.path(previousFile), current, 0o644); err != nil {
		return failed("cannot save the previous compose file", err)
	}

	problem := u.apply(latest, before)
	if problem == nil {
		os.Remove(u.path(rejectedFile))
		return Result{StateUpdated, "all changed services work"}
	}

	log.Printf("%v, restoring the previous version", problem)
	if err := os.WriteFile(u.path(rejectedFile), []byte(latestHash), 0o644); err != nil {
		log.Printf("cannot remember the rejected version: %v", err)
	}
	if err := u.replaceAndStart(current); err != nil {
		return failed(problem.Error()+", and the previous version could not be restored", err)
	}
	return Result{StateRolledBack, problem.Error()}
}

func (u *Updater) apply(compose []byte, before map[string]string) error {
	if err := u.replaceAndStart(compose); err != nil {
		return err
	}
	u.Sleep(u.CheckTime)

	after, err := u.containers(currentFile)
	if err != nil {
		return err
	}
	for service, id := range after {
		if id != "" && id == before[service] {
			continue
		}
		if err := u.check(service, id); err != nil {
			return err
		}
	}
	return nil
}

func (u *Updater) replaceAndStart(compose []byte) error {
	if err := os.WriteFile(u.path(currentFile), compose, 0o644); err != nil {
		return err
	}
	if err := u.Docker.Up(currentFile); err != nil {
		log.Print(err)
		return errors.New("docker compose up failed")
	}
	return nil
}

func (u *Updater) check(service, id string) error {
	if id == "" {
		return fmt.Errorf("%s was not started", service)
	}
	running, restarts, err := u.Docker.Running(id)
	if err != nil {
		return err
	}
	logs, err := u.Docker.Logs(id)
	if err != nil {
		return err
	}
	if !running || restarts > 0 {
		log.Printf("last messages of %s:\n%s", service, lastLines(logs, 30))
		return fmt.Errorf("%s does not run stably", service)
	}
	if message, ok := connectedMessages[service]; ok && !strings.Contains(logs, message) {
		log.Printf("last messages of %s:\n%s", service, lastLines(logs, 30))
		return fmt.Errorf("%s did not connect to the broker", service)
	}
	return nil
}

func (u *Updater) containers(file string) (map[string]string, error) {
	services, err := u.Docker.Services(file)
	if err != nil {
		return nil, err
	}
	ids := make(map[string]string, len(services))
	for _, service := range services {
		if ids[service], err = u.Docker.ContainerID(file, service); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func (u *Updater) download() ([]byte, error) {
	client := http.Client{Timeout: time.Minute}
	response, err := client.Get(u.URL)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected answer: %s", response.Status)
	}
	return io.ReadAll(io.LimitReader(response.Body, 1<<20))
}

func (u *Updater) path(file string) string {
	return filepath.Join(u.Dir, file)
}

func failed(message string, err error) Result {
	if err != nil {
		log.Printf("%s: %v", message, err)
	}
	return Result{StateFailed, message}
}

func lastLines(text string, count int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.Join(lines[max(0, len(lines)-count):], "\n")
}
