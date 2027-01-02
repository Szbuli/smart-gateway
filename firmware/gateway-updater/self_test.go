package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
)

type fakeHelper struct {
	runs, broken bool
	started      int
}

func (f *fakeHelper) HelperRuns() bool { return f.runs }

func (f *fakeHelper) StartHelper() error {
	if f.broken {
		return errors.New("cannot start")
	}
	f.started++
	f.runs = true
	return nil
}

type selfGateway struct {
	*gateway
	self   *SelfUpdater
	helper *fakeHelper
}

func newSelfGateway(t *testing.T, master string) *selfGateway {
	g := newGateway(t, master)
	g.updater.Files = updaterFiles
	g.write(updaterFiles.current, "old")
	helper := &fakeHelper{}
	return &selfGateway{g, &SelfUpdater{g.updater, helper}, helper}
}

func (g *gateway) write(file, content string) {
	g.Helper()
	if err := os.WriteFile(filepath.Join(g.updater.Dir, file), []byte(content), 0o644); err != nil {
		g.Fatal(err)
	}
}

func (g *selfGateway) expectSelf(state string) {
	g.Helper()
	if result := g.self.Run(); result.State != state {
		g.Errorf("state is %q (%s), expected %q", result.State, result.Message, state)
	}
}

func (g *selfGateway) install(connected, online bool) Result {
	g.updater.Helper = &HelperChecks{
		Connected: func() bool { return connected },
		Online:    func() bool { return online },
	}
	defer func() { g.updater.Helper = nil }()
	result := g.updater.Install()
	os.Remove(filepath.Join(g.updater.Dir, updaterFiles.new))
	g.helper.runs = false
	return result
}

func (g *selfGateway) expectFiles(expected map[string]string) {
	g.Helper()
	for file, content := range expected {
		if actual := g.docker.read(file); actual != content {
			g.Errorf("%s contains %q, expected %q", file, actual, content)
		}
	}
}

func TestUpdaterIsCurrent(t *testing.T) {
	g := newSelfGateway(t, "old")
	g.expectSelf(StateCurrent)
	if g.helper.started != 0 {
		t.Error("the helper was started")
	}
}

func TestHelperReplacesTheUpdater(t *testing.T) {
	g := newSelfGateway(t, "good")
	g.expectSelf(stateHandedOver)
	g.expectUps()
	g.expectSelf(stateHandedOver)
	if g.helper.started != 1 {
		t.Errorf("started %d helpers", g.helper.started)
	}

	if result := g.install(true, true); result.State != StateUpdated {
		t.Errorf("state is %q (%s)", result.State, result.Message)
	}
	g.expectUps(service + "=good")
	g.expectFiles(map[string]string{updaterFiles.current: "good", updaterFiles.previous: "old", serviceFiles.current: "old"})
	g.expectRemoved()

	g.expectSelf(StateCurrent)
	g.expectRemoved(service + ":old")
	g.expectFiles(map[string]string{updaterFiles.previous: ""})
}

func TestBrokenUpdaterIsRolledBack(t *testing.T) {
	g := newSelfGateway(t, "crash")
	g.expectSelf(stateHandedOver)
	if result := g.install(true, true); result.State != StateRolledBack {
		t.Errorf("state is %q (%s)", result.State, result.Message)
	}
	g.expectUps(service+"=crash", service+"=old")
	g.expectFiles(map[string]string{updaterFiles.current: "old"})
	g.expectRemoved()

	g.expectSelf(StateRolledBack)
	g.expectRemoved(service + ":crash")
	g.master = "good"
	g.expectSelf(stateHandedOver)
}

func TestUpdaterHasToConnectToTheBroker(t *testing.T) {
	for name, test := range map[string]struct {
		connected, online bool
		state             string
	}{
		"online":                   {true, true, StateUpdated},
		"only the helper connects": {true, false, StateRolledBack},
		"the broker is down":       {false, false, StateUpdated},
	} {
		t.Run(name, func(t *testing.T) {
			g := newSelfGateway(t, "good")
			g.expectSelf(stateHandedOver)
			if result := g.install(test.connected, test.online); result.State != test.state {
				t.Errorf("state is %q (%s), expected %q", result.State, result.Message, test.state)
			}
		})
	}
}

func TestHelperContinuesAfterAPowerCut(t *testing.T) {
	for version, state := range map[string]string{"good": StateUpdated, "crash": StateRolledBack} {
		t.Run(version, func(t *testing.T) {
			g := newSelfGateway(t, version)
			g.expectSelf(stateHandedOver)
			g.updater.Sleep = func(time.Duration) { panic("power cut") }
			func() {
				defer func() { recover() }()
				g.updater.Install()
			}()
			if g.docker.running[service] != version {
				t.Fatal("the new version does not run")
			}
			g.updater.Sleep = func(time.Duration) {}
			g.online = false
			if result := g.install(true, true); result.State != state {
				t.Errorf("state is %q (%s), expected %q", result.State, result.Message, state)
			}
		})
	}
}

func TestHelperCannotBeStarted(t *testing.T) {
	g := newSelfGateway(t, "good")
	g.helper.broken = true
	g.expectSelf(StateFailed)
	g.expectFiles(map[string]string{updaterFiles.new: ""})
	g.helper.broken = false
	g.expectSelf(stateHandedOver)
}

func TestHelperWithoutFiles(t *testing.T) {
	for _, missing := range []string{updaterFiles.current, updaterFiles.new} {
		g := newSelfGateway(t, "good")
		g.expectSelf(stateHandedOver)
		os.Remove(filepath.Join(g.updater.Dir, missing))
		if result := g.install(true, true); result.State != StateFailed {
			t.Errorf("without %s: state is %q (%s)", missing, result.State, result.Message)
		}
		g.expectUps()
	}
}

func TestFailedVersionCannotBeRemembered(t *testing.T) {
	g := newSelfGateway(t, "crash")
	g.expectSelf(stateHandedOver)
	previous := filepath.Join(g.updater.Dir, updaterFiles.previous)
	g.updater.Sleep = func(time.Duration) {
		os.Remove(previous)
		os.Mkdir(previous, 0o755)
	}
	if result := g.install(true, true); result.State != StateRolledBack {
		t.Errorf("state is %q (%s)", result.State, result.Message)
	}
}

func TestReplaceUpdater(t *testing.T) {
	dir := newServiceDir(t)
	if err := os.WriteFile(filepath.Join(dir, updaterFiles.new), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := installFakeDocker(t, mountsOf(t, dir))
	t.Setenv("FAKE_DOCKER_COMPOSE", "")
	t.Setenv("CHECK_TIME", "1ms")
	if err := runCommand(dir, []string{helperCommand}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, updaterFiles.new)); err == nil {
		t.Error("the new file was not removed")
	}
	if current, _ := os.ReadFile(filepath.Join(dir, updaterFiles.current)); string(current) != "new" {
		t.Errorf("the compose file contains %q", current)
	}
	content, _ := os.ReadFile(calls)
	lines := strings.Split(strings.TrimSpace(string(content)), "\n")
	if lines[len(lines)-1] != "rm --force gateway-updater-helper" {
		t.Errorf("the helper did not remove itself at the end: %q", lines)
	}
}

func TestHelperIsRemovedAfterAnError(t *testing.T) {
	for name, prepare := range map[string]func(dir string){
		"wrong check time": func(string) { t.Setenv("CHECK_TIME", "soon") },
		"no settings":      func(dir string) { os.RemoveAll(filepath.Join(dir, "resource-monitor")) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := newServiceDir(t)
			calls := installFakeDocker(t, mountsOf(t, dir))
			t.Setenv("CHECK_TIME", "")
			prepare(dir)
			if err := replaceUpdater(dir); err == nil {
				t.Error("expected an error")
			}
			if content, _ := os.ReadFile(calls); !strings.Contains(string(content), "rm --force gateway-updater-helper") {
				t.Errorf("called %s", content)
			}
		})
	}
	t.Run("no docker", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if err := replaceUpdater(newServiceDir(t)); err == nil {
			t.Error("expected an error")
		}
	})
}

func TestStartHelper(t *testing.T) {
	docker := &composeDocker{"/gateway", "/home/pi/smart-gateway", "gateway-updater"}
	calls := installFakeDocker(t, "sha256:0123\n")
	if err := docker.StartHelper(); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(calls)
	expected := []string{
		"inspect -f {{.Image}} gateway-updater",
		"rm --force gateway-updater-helper",
		"run --detach --name gateway-updater-helper --hostname gateway-updater-helper --restart unless-stopped " +
			"--network host --volumes-from gateway-updater --env TZ --env CHECK_TIME --env SSL_CERT_FILE sha256:0123 replace-updater",
	}
	if lines := strings.Split(strings.TrimSpace(string(content)), "\n"); !slices.Equal(lines, expected) {
		t.Errorf("called %q", lines)
	}
	t.Setenv("FAKE_DOCKER_FAILS", "yes")
	if err := docker.StartHelper(); err == nil {
		t.Error("the error was lost")
	}
}

func TestHelperRuns(t *testing.T) {
	docker := &composeDocker{"/gateway", "/home/pi/smart-gateway", "gateway-updater"}
	for status, expected := range map[string]bool{"running": true, "restarting": true, "exited": false} {
		installFakeDocker(t, `{"RestartCount":0,"State":{"Status":"`+status+`"}}`)
		if runs := docker.HelperRuns(); runs != expected {
			t.Errorf("%s: %t", status, runs)
		}
	}
	t.Setenv("FAKE_DOCKER_FAILS", "yes")
	if docker.HelperRuns() {
		t.Error("a missing helper runs")
	}
}

type fakeMessage struct {
	paho.Message
	payload string
}

func (f fakeMessage) Payload() []byte { return []byte(f.payload) }

func (f *fakeBroker) Subscribe(topic string, _ byte, handler paho.MessageHandler) paho.Token {
	handler(f, fakeMessage{payload: f.retained[topic]})
	return &paho.DummyToken{}
}

func TestHelperClient(t *testing.T) {
	client, broker := newTestClient(false)
	helper := &helperClient{mqttClient: client}
	options := helper.options()
	if options.WillEnabled || options.ClientID == client.options().ClientID {
		t.Error("the helper acts as the updater")
	}

	helper.report(selfUpdate, Result{StateUpdated, "works"})
	broker.retained[statusTopic] = "online"
	options.OnConnect(broker)
	if !helper.updaterOnline.Load() {
		t.Error("did not notice that the updater is online")
	}
	if values := broker.json(t, selfTopic); values["state"] != "updated" {
		t.Errorf("published %v", values)
	}
	if len(broker.retained) != 2 {
		t.Errorf("published %v", broker.retained)
	}

	helper.onStatus(nil, fakeMessage{payload: "offline"})
	if helper.updaterOnline.Load() {
		t.Error("did not notice that the updater is offline")
	}
}
