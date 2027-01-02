package main

import (
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const service = "resource-monitor"

var (
	currentFile  = serviceFiles.current
	newFile      = serviceFiles.new
	previousFile = serviceFiles.previous
	rejectedFile = serviceFiles.rejected
)

type fakeDocker struct {
	dir     string
	running map[string]string
	checks  map[string]int
	ups     []string
	noImage bool
	broken  string
	removed []string
}

func (f *fakeDocker) read(file string) string {
	content, _ := os.ReadFile(filepath.Join(f.dir, file))
	return string(content)
}

func versions(compose string) map[string]string {
	result := map[string]string{}
	for _, field := range strings.Fields(compose) {
		if name, version, found := strings.Cut(field, "="); found {
			result[name] = version
		} else {
			result[service] = field
		}
	}
	return result
}

func (f *fakeDocker) fail(operation string) error {
	if f.broken == operation {
		return errors.New(operation + " failed")
	}
	return nil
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

func (f *fakeDocker) Up(file, service string) error {
	version := versions(f.read(file))[service]
	f.ups = append(f.ups, service+"="+version)
	if version == "no-start" {
		return errors.New("no such device")
	}
	if version == "no-container" {
		delete(f.running, service)
		return nil
	}
	if f.running[service] != version {
		f.running[service] = version
		f.checks[service] = 0
	}
	return nil
}

func (f *fakeDocker) Services(file string) ([]string, error) {
	return slices.Collect(maps.Keys(versions(f.read(file)))), f.fail("services " + file)
}

func (f *fakeDocker) ContainerID(_, service string) (string, error) {
	if f.running[service] == "" {
		return "", nil
	}
	version := f.running[service]
	return service + "=" + version, f.fail("id " + version)
}

func (f *fakeDocker) State(id string) (string, int, error) {
	if err := f.fail("state"); err != nil {
		return "", 0, err
	}
	name, version, _ := strings.Cut(id, "=")
	f.checks[name]++
	checks := f.checks[name]
	switch version {
	case "crash":
		return "restarting", checks, nil
	case "stopped":
		return "exited", 0, nil
	case "stuck":
		return "restarting", 1, nil
	case "slow":
		if checks < 5 {
			return "running", 0, nil
		} else if checks < 8 {
			return "restarting", 1, nil
		}
		return "running", 1, nil
	case "late-crash":
		return "running", checks / 10, nil
	}
	return "running", 0, nil
}

func (f *fakeDocker) Logs(string) (string, error) { return "", f.fail("logs") }

func (f *fakeDocker) Images(file string) ([]string, error) {
	var images []string
	for name, version := range versions(f.read(file)) {
		images = append(images, name+":"+version)
	}
	return images, f.fail("images " + file)
}

func (f *fakeDocker) RemoveImage(image string) error {
	if err := f.fail("remove " + image); err != nil {
		return err
	}
	f.removed = append(f.removed, image)
	return nil
}

type gateway struct {
	*testing.T
	docker  *fakeDocker
	updater *Updater
	master  string
	online  bool
}

func newGateway(t *testing.T, master string) *gateway {
	dir := t.TempDir()
	g := &gateway{T: t, master: master, online: true}
	g.docker = &fakeDocker{dir: dir, running: map[string]string{service: "old"}, checks: map[string]int{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !g.online {
			w.WriteHeader(http.StatusBadGateway)
		}
		w.Write([]byte(g.master))
	}))
	t.Cleanup(server.Close)
	g.updater = &Updater{
		Dir:    dir,
		Files:  serviceFiles,
		URL:    server.URL,
		Docker: g.docker,
		Sleep:  func(time.Duration) {},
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
	if !maps.Equal(g.docker.running, versions(version)) || g.docker.read(currentFile) != version {
		g.Errorf("runs %v with compose file %q, expected %q", g.docker.running, g.docker.read(currentFile), version)
	}
	if _, err := os.Stat(filepath.Join(g.updater.Dir, newFile)); err == nil {
		g.Error("the downloaded file was not removed")
	}
}

func (g *gateway) expectUps(expected ...string) {
	g.Helper()
	if !slices.Equal(g.docker.ups, expected) {
		g.Errorf("started %v, expected %v", g.docker.ups, expected)
	}
}

func (g *gateway) expectRemoved(expected ...string) {
	g.Helper()
	if !slices.Equal(g.docker.removed, expected) {
		g.Errorf("removed %v, expected %v", g.docker.removed, expected)
	}
}

func (g *gateway) install(compose string) {
	g.docker.running = versions(compose)
	if err := os.WriteFile(filepath.Join(g.updater.Dir, currentFile), []byte(compose), 0o644); err != nil {
		g.Fatal(err)
	}
}

func TestNothingToUpdate(t *testing.T) {
	g := newGateway(t, "old")
	g.expect(StateCurrent, "old")
	g.expectUps()
}

func TestWorkingUpdate(t *testing.T) {
	g := newGateway(t, "good")
	g.expect(StateUpdated, "good")
	if g.docker.read(previousFile) != "old" {
		t.Error("the previous compose file was not kept")
	}
}

func TestBrokenVersionsAreRolledBack(t *testing.T) {
	for _, version := range []string{"crash", "late-crash", "stopped", "stuck", "no-start", "no-container"} {
		t.Run(version, func(t *testing.T) {
			g := newGateway(t, version)
			g.expect(StateRolledBack, "old")
			g.expectUps(service+"="+version, service+"=old")

			g.expect(StateRolledBack, "old")
			g.expectUps(service+"="+version, service+"=old")
			g.master = "good"
			g.expect(StateUpdated, "good")
		})
	}
}

func TestOneRestartIsAllowed(t *testing.T) {
	g := newGateway(t, "slow")
	g.expect(StateUpdated, "slow")
	if checks := g.docker.checks[service]; checks != 7+checksPerPeriod {
		t.Errorf("checked %d times", checks)
	}
}

func TestServicesAreReplacedOneByOne(t *testing.T) {
	g := newGateway(t, "a=2 b=1 c=2")
	g.install("a=1 b=1 c=1")
	g.updater.Sleep = func(time.Duration) {
		if g.docker.running["c"] == "2" && g.docker.checks["a"] < checksPerPeriod {
			t.Error("c was replaced before a was stable")
		}
	}
	g.expect(StateUpdated, "a=2 b=1 c=2")
	g.expectUps("a=2", "b=1", "c=2")
	if g.docker.checks["b"] != 0 {
		t.Error("waited for a service that did not change")
	}
}

func TestAllServicesAreRolledBack(t *testing.T) {
	g := newGateway(t, "a=2 b=crash c=2")
	g.install("a=1 b=1 c=1")
	g.expect(StateRolledBack, "a=1 b=1 c=1")
	g.expectUps("a=2", "b=crash", "a=1", "b=1", "c=1")
}

func TestRollbackContinuesAfterAnError(t *testing.T) {
	g := newGateway(t, "a=good b=crash")
	g.install("a=no-start b=1")
	result := g.updater.Run()
	if result.State != StateFailed || g.docker.running["b"] != "1" {
		t.Errorf("state is %q, running %v", result.State, g.docker.running)
	}
}

func TestInterruptedUpdateIsContinued(t *testing.T) {
	g := newGateway(t, "a=2 b=2")
	g.install("a=1 b=1")
	g.updater.Sleep = func(time.Duration) { panic("power failure") }
	func() {
		defer func() { recover() }()
		g.updater.Run()
	}()
	g.updater.Sleep = func(time.Duration) {}
	g.expect(StateUpdated, "a=2 b=2")
}

func TestReplacedImagesAreRemoved(t *testing.T) {
	g := newGateway(t, "a=2 b=1 c=2")
	g.install("a=1 b=1 c=1 d=1")
	g.docker.running = versions("a=1 b=1 c=1")
	g.updater.Sleep = func(time.Duration) { g.expectRemoved() }
	g.expect(StateUpdated, "a=2 b=1 c=2")
	g.expectRemoved("a:1", "c:1", "d:1")

	g.expect(StateCurrent, "a=2 b=1 c=2")
	g.expectRemoved("a:1", "c:1", "d:1")
}

func TestRejectedImagesAreRemoved(t *testing.T) {
	g := newGateway(t, "a=2 b=crash c=1")
	g.install("a=1 b=1 c=1")
	g.expect(StateRolledBack, "a=1 b=1 c=1")
	g.expectRemoved("a:2", "b:crash")
}

func TestImagesAreKeptAfterAFailure(t *testing.T) {
	g := newGateway(t, "a=2 b=crash")
	g.install("a=no-start b=1")
	if result := g.updater.Run(); result.State != StateFailed {
		t.Errorf("state is %q (%s)", result.State, result.Message)
	}
	g.expectRemoved()
}

func TestImageErrorsDoNotFailTheUpdate(t *testing.T) {
	for operation, removed := range map[string][]string{
		"images " + previousFile: nil,
		"images " + currentFile:  nil,
		"remove a:1":             {"b:1"},
	} {
		t.Run(operation, func(t *testing.T) {
			g := newGateway(t, "a=2 b=2")
			g.install("a=1 b=1")
			g.docker.broken = operation
			g.expect(StateUpdated, "a=2 b=2")
			g.expectRemoved(removed...)
		})
	}
}

func TestInvalidFile(t *testing.T) {
	g := newGateway(t, "invalid")
	g.expect(StateFailed, "old")
	g.expectUps()
}

func TestMissingImage(t *testing.T) {
	g := newGateway(t, "good")
	g.docker.noImage = true
	g.expect(StateFailed, "old")
	g.docker.noImage = false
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
	g.expectUps()
}

func TestDockerErrors(t *testing.T) {
	for operation, state := range map[string]string{
		"services " + newFile:     StateFailed,
		"services " + currentFile: StateFailed,
		"id old":                  StateFailed,
		"id crash":                StateRolledBack,
		"state":                   StateRolledBack,
		"logs":                    StateRolledBack,
	} {
		t.Run(operation, func(t *testing.T) {
			g := newGateway(t, "crash")
			g.docker.broken = operation
			if result := g.updater.Run(); result.State != state {
				t.Errorf("state is %q (%s), expected %q", result.State, result.Message, state)
			}
			if g.docker.read(currentFile) != "old" {
				t.Error("the compose file was replaced")
			}
		})
	}
}

func TestFilesThatCannotBeWritten(t *testing.T) {
	for file, state := range map[string]string{
		newFile:      StateFailed,
		previousFile: StateFailed,
		rejectedFile: StateRolledBack,
	} {
		t.Run(file, func(t *testing.T) {
			g := newGateway(t, "crash")
			if err := os.MkdirAll(filepath.Join(g.updater.Dir, file, "directory"), 0o755); err != nil {
				t.Fatal(err)
			}
			if result := g.updater.Run(); result.State != state {
				t.Errorf("state is %q (%s), expected %q", result.State, result.Message, state)
			}
			if g.docker.running[service] != "old" {
				t.Errorf("runs %v", g.docker.running)
			}
		})
	}
}

func TestComposeFileCannotBeReplaced(t *testing.T) {
	g := newGateway(t, "good")
	file := filepath.Join(g.updater.Dir, currentFile)
	g.updater.Sleep = func(time.Duration) {
		os.Remove(file)
		os.Mkdir(file, 0o755)
	}
	if result := g.updater.Run(); result.State != StateFailed {
		t.Errorf("state is %q (%s)", result.State, result.Message)
	}
}

func TestMissingComposeFile(t *testing.T) {
	g := newGateway(t, "good")
	os.Remove(filepath.Join(g.updater.Dir, currentFile))
	if result := g.updater.Run(); result.State != StateFailed {
		t.Errorf("state is %q (%s)", result.State, result.Message)
	}
	g.expectUps()
}

func TestUnreachableServer(t *testing.T) {
	g := newGateway(t, "good")
	g.updater.URL = "http://127.0.0.1:0"
	g.expect(StateFailed, "old")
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

func TestIncompleteSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.ini")
	if _, err := readSettings(file); err == nil {
		t.Error("read a missing file")
	}
	os.WriteFile(file, []byte("; comment\n# comment\n[mqtt]\nhost = broker\n"), 0o600)
	if _, err := readSettings(file); err == nil || !strings.Contains(err.Error(), "mqtt.port") {
		t.Errorf("error is %v", err)
	}
}
