package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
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

const (
	allowedRestarts = 1
	checksPerPeriod = 12
	maxCheckPeriods = 4
)

type Result struct {
	State   string
	Message string
}

type Docker interface {
	Validate(file string) error
	Pull(file string) error
	Up(file, service string) error
	Services(file string) ([]string, error)
	ContainerID(file, service string) (string, error)
	State(id string) (status string, restarts int, err error)
	Logs(id string) (string, error)
	Images(file string) ([]string, error)
	RemoveImage(image string) error
}

type Updater struct {
	Dir       string
	URL       string
	Docker    Docker
	CheckTime time.Duration
	Sleep     func(time.Duration)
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

	problem := u.apply(before)
	if problem == nil {
		if err := os.WriteFile(u.path(currentFile), latest, 0o644); err != nil {
			return failed("cannot replace the compose file", err)
		}
		os.Remove(u.path(rejectedFile))
		u.removeImages(previousFile)
		return Result{StateUpdated, "all changed services work"}
	}

	log.Printf("%v, restoring the previous version", problem)
	if err := os.WriteFile(u.path(rejectedFile), []byte(latestHash), 0o644); err != nil {
		log.Printf("cannot remember the rejected version: %v", err)
	}
	if err := u.restore(); err != nil {
		return failed(problem.Error()+", and the previous version could not be restored", err)
	}
	u.removeImages(newFile)
	return Result{StateRolledBack, problem.Error()}
}

func (u *Updater) apply(before map[string]string) error {
	for _, service := range slices.Sorted(maps.Keys(before)) {
		if err := u.Docker.Up(newFile, service); err != nil {
			log.Print(err)
			return fmt.Errorf("%s could not be started", service)
		}
		id, err := u.Docker.ContainerID(newFile, service)
		if err != nil {
			return err
		}
		if id != "" && id == before[service] {
			continue
		}
		log.Printf("started the new version of %s", service)
		if err := u.waitUntilStable(service, id); err != nil {
			return err
		}
	}
	return nil
}

func (u *Updater) restore() error {
	services, err := u.Docker.Services(currentFile)
	if err != nil {
		return err
	}
	slices.Sort(services)
	var problems []error
	for _, service := range services {
		problems = append(problems, u.Docker.Up(currentFile, service))
	}
	return errors.Join(problems...)
}

func (u *Updater) waitUntilStable(service, id string) error {
	if id == "" {
		return fmt.Errorf("%s was not started", service)
	}
	stableChecks, knownRestarts := 0, 0
	for range checksPerPeriod * maxCheckPeriods {
		u.Sleep(u.CheckTime / checksPerPeriod)
		status, restarts, err := u.Docker.State(id)
		if err != nil {
			return err
		}
		if restarts > allowedRestarts || (status != "running" && status != "restarting") {
			break
		}
		if status == "running" && restarts == knownRestarts {
			stableChecks++
		} else {
			stableChecks, knownRestarts = 0, restarts
		}
		if stableChecks == checksPerPeriod {
			return nil
		}
	}
	logs, err := u.Docker.Logs(id)
	if err != nil {
		logs = err.Error()
	}
	log.Printf("last messages of %s:\n%s", service, lastLines(logs, 30))
	return fmt.Errorf("%s does not run stably", service)
}

func (u *Updater) removeImages(replacedFile string) {
	replaced, err := u.Docker.Images(replacedFile)
	if err != nil {
		log.Printf("cannot list the replaced images: %v", err)
		return
	}
	current, err := u.Docker.Images(currentFile)
	if err != nil {
		log.Printf("cannot list the current images: %v", err)
		return
	}
	slices.Sort(replaced)
	for _, image := range slices.Compact(replaced) {
		if slices.Contains(current, image) {
			continue
		}
		if err := u.Docker.RemoveImage(image); err != nil {
			log.Printf("cannot remove an old image: %v", err)
			continue
		}
		log.Printf("removed the image %s", image)
	}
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
	log.Printf("%s: %v", message, err)
	return Result{StateFailed, message}
}

func lastLines(text string, count int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.Join(lines[max(0, len(lines)-count):], "\n")
}
