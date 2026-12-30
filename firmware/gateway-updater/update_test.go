package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeDocker struct {
	dir     string
	running string
	ups     int
	noImage bool
}

func (f *fakeDocker) read(file string) string {
	content, _ := os.ReadFile(filepath.Join(f.dir, file))
	return string(content)
}

func (f *fakeDocker) Validate(file string) error {
	if f.read(file) == "invalid" {
		return errors.New("invalid")
	}
	return nil
}

func (f *fakeDocker) Pull(string) error {
	if f.noImage {
		return errors.New("not found")
	}
	return nil
}

func (f *fakeDocker) Up(file string) error {
	f.ups++
	if f.read(file) == "no-start" {
		return errors.New("no such device")
	}
	f.running = f.read(file)
	return nil
}

func (f *fakeDocker) Services(string) ([]string, error) { return []string{"resource-monitor"}, nil }

func (f *fakeDocker) ContainerID(string, string) (string, error) { return f.running, nil }

func (f *fakeDocker) Running(id string) (bool, int, error) {
	if id == "crash" {
		return true, 4, nil
	}
	return id != "stopped", 0, nil
}

func (f *fakeDocker) Logs(id string) (string, error) {
	if id == "silent" {
		return "starting", nil
	}
	return "INFO:root:Connected with result code 0", nil
}

type gateway struct {
	*testing.T
	docker  *fakeDocker
	updater *Updater
	master  string
	online  bool
	broker  bool
}

func newGateway(t *testing.T, master string) *gateway {
	dir := t.TempDir()
	g := &gateway{T: t, docker: &fakeDocker{dir: dir, running: "old"}, master: master, online: true, broker: true}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !g.online {
			w.WriteHeader(http.StatusBadGateway)
		}
		w.Write([]byte(g.master))
	}))
	t.Cleanup(server.Close)
	g.updater = &Updater{
		Dir:             dir,
		URL:             server.URL,
		Docker:          g.docker,
		BrokerReachable: func() bool { return g.broker },
		Sleep:           func(time.Duration) {},
	}
	for file, content := range map[string]string{".env": "", currentFile: "old"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func (g *gateway) expect(state, version string) {
	g.Helper()
	result := g.updater.Run()
	if result.State != state {
		g.Errorf("state is %q (%s), expected %q", result.State, result.Message, state)
	}
	if g.docker.running != version || g.docker.read(currentFile) != version {
		g.Errorf("runs %q with compose file %q, expected %q", g.docker.running, g.docker.read(currentFile), version)
	}
	if _, err := os.Stat(filepath.Join(g.updater.Dir, newFile)); err == nil {
		g.Error("the downloaded file was not removed")
	}
}

func (g *gateway) expectUps(count int) {
	g.Helper()
	if g.docker.ups != count {
		g.Errorf("started the services %d times, expected %d", g.docker.ups, count)
	}
}

func TestNothingToUpdate(t *testing.T) {
	g := newGateway(t, "old")
	g.expect(StateCurrent, "old")
	g.expectUps(0)
}

func TestWorkingUpdate(t *testing.T) {
	g := newGateway(t, "good")
	g.expect(StateUpdated, "good")
	if g.docker.read(previousFile) != "old" {
		t.Error("the previous compose file was not kept")
	}
}

func TestBrokenVersionsAreRolledBack(t *testing.T) {
	for _, version := range []string{"crash", "stopped", "silent", "no-start"} {
		t.Run(version, func(t *testing.T) {
			g := newGateway(t, version)
			g.expect(StateRolledBack, "old")
			g.expectUps(2)

			g.expect(StateRolledBack, "old")
			g.expectUps(2)
			g.master = "good"
			g.expect(StateUpdated, "good")
		})
	}
}

func TestInvalidFile(t *testing.T) {
	g := newGateway(t, "invalid")
	g.expect(StateFailed, "old")
	g.expectUps(0)
}

func TestMissingImage(t *testing.T) {
	g := newGateway(t, "good")
	g.docker.noImage = true
	g.expect(StateFailed, "old")
	g.docker.noImage = false
	g.expect(StateUpdated, "good")
}

func TestBrokerDown(t *testing.T) {
	g := newGateway(t, "good")
	g.broker = false
	g.expect(StateFailed, "old")
	g.expectUps(0)
	g.broker = true
	g.expect(StateUpdated, "good")
}

func TestNoInternet(t *testing.T) {
	g := newGateway(t, "good")
	g.online = false
	g.expect(StateFailed, "old")
}

func TestMissingEnvFile(t *testing.T) {
	g := newGateway(t, "good")
	os.Remove(filepath.Join(g.updater.Dir, ".env"))
	g.expect(StateFailed, "old")
	g.expectUps(0)
}

func TestNextUpdate(t *testing.T) {
	budapest, err := time.LoadLocation("Europe/Budapest")
	if err != nil {
		t.Fatal(err)
	}
	for now, expected := range map[string]string{
		"2026-12-30 01:00:00": "2026-12-30 03:10:00",
		"2026-12-30 03:10:00": "2026-12-31 03:10:00",
		"2026-12-31 12:00:00": "2027-01-01 03:10:00",
	} {
		start, _ := time.ParseInLocation(time.DateTime, now, budapest)
		if next := nextUpdate(start, 10*time.Minute).Format(time.DateTime); next != expected {
			t.Errorf("after %s: %s, expected %s", now, next, expected)
		}
	}
}

func TestReadSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.ini")
	content := strings.ReplaceAll("[logger]\nlogLevel = INFO\n[mqtt]\nhost = broker\nport = 8883\nusername = me\n"+
		"password = a=b%%c\nbaseTopic = smarthome/rpi/\n[rpi]\ndeviceName = dev\n", "\n", "\r\n")
	os.WriteFile(file, []byte(content), 0o600)
	settings, err := readSettings(file)
	expected := Settings{"broker", "8883", "me", "a=b%c", "smarthome/rpi/", "dev"}
	if err != nil || settings != expected {
		t.Errorf("read %+v, %v", settings, err)
	}
}
