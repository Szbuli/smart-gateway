package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	if calls := os.Getenv("FAKE_DOCKER_CALLS"); calls != "" {
		os.Exit(fakeDockerCommand(calls))
	}
	os.Exit(m.Run())
}

func fakeDockerCommand(calls string) int {
	file, err := os.OpenFile(calls, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return 2
	}
	defer file.Close()
	fmt.Fprintln(file, strings.Join(os.Args[1:], " "))
	if os.Getenv("FAKE_DOCKER_FAILS") != "" {
		fmt.Fprintln(os.Stderr, "daemon is not running")
		return 1
	}
	if output, found := os.LookupEnv("FAKE_DOCKER_" + strings.ToUpper(os.Args[1])); found {
		fmt.Print(output)
		return 0
	}
	fmt.Print(os.Getenv("FAKE_DOCKER_OUTPUT"))
	return 0
}

func installFakeDocker(t *testing.T, output string) (calls string) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	name := "docker"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), program, 0o755); err != nil {
		t.Fatal(err)
	}
	calls = filepath.Join(dir, "calls")
	t.Setenv("PATH", dir)
	t.Setenv("FAKE_DOCKER_CALLS", calls)
	t.Setenv("FAKE_DOCKER_OUTPUT", output)
	return calls
}

func mountsOf(t *testing.T, destination string) string {
	t.Helper()
	mounts, err := json.Marshal([]map[string]string{
		{"Source": "/var/run/docker.sock", "Destination": "/var/run/docker.sock"},
		{"Source": "/home/pi/smart-gateway", "Destination": destination},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(mounts)
}

func TestHostDirectoryIsFound(t *testing.T) {
	installFakeDocker(t, mountsOf(t, "/gateway"))
	docker, err := newComposeDocker("/gateway")
	if err != nil {
		t.Fatal(err)
	}
	if docker.hostDir != "/home/pi/smart-gateway" {
		t.Errorf("found %s", docker.hostDir)
	}
}

func TestHostDirectoryIsNotFound(t *testing.T) {
	for name, output := range map[string]string{
		"not mounted":  mountsOf(t, "/other"),
		"not readable": "no json",
	} {
		t.Run(name, func(t *testing.T) {
			installFakeDocker(t, output)
			if _, err := newComposeDocker("/gateway"); err == nil {
				t.Error("expected an error")
			}
		})
	}
	t.Run("docker does not answer", func(t *testing.T) {
		installFakeDocker(t, "")
		t.Setenv("FAKE_DOCKER_FAILS", "yes")
		if _, err := newComposeDocker("/gateway"); err == nil || !strings.Contains(err.Error(), "daemon is not running") {
			t.Errorf("error is %v", err)
		}
	})
}

func TestComposeCommands(t *testing.T) {
	docker := &composeDocker{"/gateway", "/home/pi/smart-gateway", "gateway-updater"}
	for expected, call := range map[string]func() error{
		"config --images": func() error {
			_, err := docker.Images(newFile)
			return err
		},
		"config --quiet":           func() error { return docker.Validate(newFile) },
		"pull --quiet":             func() error { return docker.Pull(newFile) },
		"up --detach mqtt-gateway": func() error { return docker.Up(newFile, "mqtt-gateway") },
	} {
		t.Run(expected, func(t *testing.T) {
			calls := installFakeDocker(t, "")
			if err := call(); err != nil {
				t.Fatal(err)
			}
			content, _ := os.ReadFile(calls)
			expected := "compose --project-directory /home/pi/smart-gateway --env-file /gateway/.env --file " +
				path.Join("/gateway", newFile) + " " + expected
			if strings.TrimSpace(string(content)) != expected {
				t.Errorf("called %s, expected %s", content, expected)
			}
			t.Setenv("FAKE_DOCKER_FAILS", "yes")
			if err := call(); err == nil {
				t.Error("the error was lost")
			}
		})
	}
}

func TestImageIsRemovedWithoutForce(t *testing.T) {
	docker := &composeDocker{"/gateway", "/home/pi/smart-gateway", "gateway-updater"}
	calls := installFakeDocker(t, "")
	if err := docker.RemoveImage("szbuli/mqtt-gateway:1.0.3"); err != nil {
		t.Fatal(err)
	}
	if content, _ := os.ReadFile(calls); strings.TrimSpace(string(content)) != "image rm szbuli/mqtt-gateway:1.0.3" {
		t.Errorf("called %s", content)
	}
	t.Setenv("FAKE_DOCKER_FAILS", "yes")
	if err := docker.RemoveImage("szbuli/mqtt-gateway:1.0.3"); err == nil {
		t.Error("the error was lost")
	}
}

func TestDockerAnswers(t *testing.T) {
	docker := &composeDocker{"/gateway", "/home/pi/smart-gateway", "gateway-updater"}

	installFakeDocker(t, "mqtt-gateway\nzigbee2mqtt\n")
	services, err := docker.Services(newFile)
	if err != nil || !slices.Equal(services, []string{"mqtt-gateway", "zigbee2mqtt"}) {
		t.Errorf("services are %v, %v", services, err)
	}

	images, err := docker.Images(newFile)
	if err != nil || !slices.Equal(images, []string{"mqtt-gateway", "zigbee2mqtt"}) {
		t.Errorf("images are %v, %v", images, err)
	}

	t.Setenv("FAKE_DOCKER_OUTPUT", "0123abcd\n")
	if id, err := docker.ContainerID(newFile, "mqtt-gateway"); err != nil || id != "0123abcd" {
		t.Errorf("container is %q, %v", id, err)
	}
	if logs, err := docker.Logs("0123abcd"); err != nil || logs != "0123abcd\n" {
		t.Errorf("logs are %q, %v", logs, err)
	}

	t.Setenv("FAKE_DOCKER_OUTPUT", `{"RestartCount":2,"State":{"Status":"restarting"}}`)
	if status, restarts, err := docker.State("0123abcd"); err != nil || status != "restarting" || restarts != 2 {
		t.Errorf("state is %s, %d, %v", status, restarts, err)
	}

	t.Setenv("FAKE_DOCKER_FAILS", "yes")
	if _, _, err := docker.State("0123abcd"); err == nil {
		t.Error("the error was lost")
	}
}
