package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Szbuli/smarthome/firmware/gateway-updater/internal/canota"
)

const testVersions = "x-can-firmware:\n  sensor-controller: 1.1.4\n  relay-controller: 1.2.0\n"

type fakeUploader struct {
	version  string
	trial    bool
	err      error
	attempts int
	closed   int
}

func (f *fakeUploader) Info() (canota.Info, error) {
	if f.version == "" {
		return canota.Info{}, errors.New("no answer")
	}
	return canota.Info{Version: f.version, Slot: 1, OnTrial: f.trial}, nil
}

func (f *fakeUploader) Update(firmware canota.Package) error {
	f.attempts++
	if f.err == nil {
		f.version = firmware.Version
	}
	return f.err
}

func (f *fakeUploader) Close() error {
	f.closed++
	return nil
}

type fakeBus map[string]*fakeUploader

func (b fakeBus) updater(t *testing.T, compose string) *DeviceUpdater {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, currentFile), []byte(compose), 0o644); err != nil {
		t.Fatal(err)
	}
	return &DeviceUpdater{
		Dir:    dir,
		HasBus: func() bool { return true },
		Find: func() (devices []canota.Device, err error) {
			for _, name := range []string{"sensor-controller 5", "relay-controller 5", "relay-controller 6"} {
				if b[name] != nil {
					device, err := canota.ParseDevice(name[:len(name)-2], name[len(name)-1:])
					if err != nil {
						t.Fatal(err)
					}
					devices = append(devices, device)
				}
			}
			return devices, nil
		},
		Open: func(device canota.Device) (Uploader, error) {
			if uploader := b[device.String()]; uploader != nil {
				return uploader, nil
			}
			return nil, errors.New("network is down")
		},
		Fetch: func(t canota.DeviceType, version string) (canota.Package, error) {
			return canota.Package{Name: t.Name, Version: version}, nil
		},
	}
}

func check(t *testing.T, got Result, state, message string) {
	t.Helper()
	if got.State != state || got.Message != message {
		t.Errorf("got %q: %q", got.State, got.Message)
	}
}

func TestOnlyDevicesWithAnotherVersionAreUpdated(t *testing.T) {
	bus := fakeBus{"sensor-controller 5": {version: "1.1.4"}, "relay-controller 5": {version: "1.1.0"}, "relay-controller 6": {version: "1.3.0"}}
	updater := bus.updater(t, testVersions)
	check(t, updater.Run(), StateUpdated, "relay-controller 5: 1.2.0; relay-controller 6: 1.2.0")
	check(t, updater.Run(), StateCurrent, "nothing to update")
	for name, uploader := range bus {
		if uploader.closed != 2 || (uploader.attempts == 0) != strings.HasPrefix(name, "sensor") {
			t.Errorf("%s: %v", name, uploader)
		}
	}
}

func TestNoDeviceToUpdate(t *testing.T) {
	relay := fakeBus{"relay-controller 5": {version: "1.1.0"}}
	check(t, relay.updater(t, "services: {}").Run(), StateCurrent, "nothing to update")
	check(t, relay.updater(t, "x-can-firmware:\n  sensor-controller: 1.1.4").Run(), StateCurrent, "nothing to update")
	check(t, fakeBus{}.updater(t, testVersions).Run(), StateCurrent, "nothing to update")
	updater := relay.updater(t, testVersions)
	updater.HasBus = func() bool { return false }
	check(t, updater.Run(), StateCurrent, "nothing to update")
	if relay["relay-controller 5"].attempts != 0 {
		t.Error("the device was updated")
	}
}

func TestRejectedFirmwareIsNotInstalledAgain(t *testing.T) {
	bus := fakeBus{"sensor-controller 5": {version: "1.1.3"}, "relay-controller 5": {version: "1.1.0", err: canota.ErrRejected},
		"relay-controller 6": {version: "1.1.0"}}
	updater := bus.updater(t, testVersions)
	check(t, updater.Run(), StateFailed, "relay-controller 5: firmware rejected; relay-controller 6: version 1.2.0 failed here before; "+
		"sensor-controller 5: 1.1.4")
	check(t, updater.Run(), StateFailed, "relay-controller 5: version 1.2.0 failed here before; "+
		"relay-controller 6: version 1.2.0 failed here before")
	if bus["relay-controller 5"].attempts != 1 || bus["relay-controller 6"].attempts != 0 {
		t.Error("the rejected firmware was installed again")
	}

	bus["relay-controller 5"].err = nil
	newer := strings.Replace(testVersions, "1.2.0", "1.2.1", 1)
	if err := os.WriteFile(filepath.Join(updater.Dir, currentFile), []byte(newer), 0o644); err != nil {
		t.Fatal(err)
	}
	check(t, updater.Run(), StateUpdated, "relay-controller 5: 1.2.1; relay-controller 6: 1.2.1")
}

func TestInterruptedTransferIsRepeated(t *testing.T) {
	bus := fakeBus{"relay-controller 5": {version: "1.1.0", err: errors.New("no progress")}}
	updater := bus.updater(t, testVersions)
	for range 2 {
		check(t, updater.Run(), StateFailed, "relay-controller 5: no progress")
	}
	if attempts := bus["relay-controller 5"].attempts; attempts != 2 {
		t.Errorf("%d attempts", attempts)
	}
}

func TestProblemDoesNotStopTheOtherDevices(t *testing.T) {
	bus := fakeBus{"sensor-controller 5": {version: "1.1.3"}, "relay-controller 5": {}, "relay-controller 6": {version: "1.1.0"}}
	updater := bus.updater(t, testVersions)
	updater.Fetch = func(deviceType canota.DeviceType, version string) (canota.Package, error) {
		if deviceType.Name == "sensor-controller" {
			return canota.Package{}, errors.New("404 Not Found")
		}
		return canota.Package{Version: version}, nil
	}
	check(t, updater.Run(), StateFailed, "sensor-controller 5: 404 Not Found; relay-controller 5: no answer; relay-controller 6: 1.2.0")

	updater.Open = func(canota.Device) (Uploader, error) { return nil, errors.New("network is down") }
	if result := updater.Run(); result.State != StateFailed || strings.Count(result.Message, "network is down") != 3 {
		t.Errorf("got %v", result)
	}
}

func TestDeviceUpdateFails(t *testing.T) {
	bus := fakeBus{"relay-controller 5": {version: "1.1.0"}}
	for name, compose := range map[string]string{
		"invalid file":    "a: b: c",
		"unknown type":    "x-can-firmware:\n  gateway: 1.0.0",
		"invalid version": "x-can-firmware:\n  relay-controller: latest",
	} {
		t.Run(name, func(t *testing.T) {
			check(t, bus.updater(t, compose).Run(), StateFailed, "cannot read the versions of the firmware")
		})
	}
	t.Run("no compose file", func(t *testing.T) {
		updater := bus.updater(t, "")
		updater.Dir = t.TempDir()
		check(t, updater.Run(), StateFailed, "cannot read the versions of the firmware")
	})
	t.Run("no CAN", func(t *testing.T) {
		updater := bus.updater(t, testVersions)
		updater.Find = func() ([]canota.Device, error) { return nil, errors.New("network is down") }
		check(t, updater.Run(), StateFailed, "cannot use the CAN bus")
	})
	t.Run("damaged list of rejected versions", func(t *testing.T) {
		updater := bus.updater(t, testVersions)
		os.WriteFile(filepath.Join(updater.Dir, rejectedFirmwareFile), []byte("{"), 0o644)
		if result := updater.Run(); result.State != StateFailed {
			t.Errorf("got %v", result)
		}
	})
	t.Run("unreadable list of rejected versions", func(t *testing.T) {
		updater := bus.updater(t, testVersions)
		os.Mkdir(filepath.Join(updater.Dir, rejectedFirmwareFile), 0o755)
		if result := updater.Run(); result.State != StateFailed {
			t.Errorf("got %v", result)
		}
	})
}

func TestComposeFileSetsTheFirmware(t *testing.T) {
	versions, err := (&DeviceUpdater{Dir: ".."}).versions()
	if err != nil || len(versions) != 2 {
		t.Errorf("got %v, %v", versions, err)
	}
}

func TestFetchFirmware(t *testing.T) {
	var content bytes.Buffer
	archive := zip.NewWriter(&content)
	for name, text := range map[string]string{"slot_a.bin": "a", "slot_b.bin": "b",
		"manifest.json": `{"name": "relay-controller", "version": "1.2.0", "deviceType": 2}`} {
		file, _ := archive.Create(name)
		file.Write([]byte(text))
	}
	archive.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/relay-controller-v1.2.0/relay-controller-1.2.0.ota", "/relay-controller-v1.3.0/relay-controller-1.3.0.ota":
			w.Write(content.Bytes())
		case "/relay-controller-v1.4.0/relay-controller-1.4.0.ota":
			w.Write([]byte("no archive"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	relay, err := canota.TypeByName("relay-controller")
	if err != nil {
		t.Fatal(err)
	}
	if firmware, err := fetchFirmware(server.URL, relay, "1.2.0"); err != nil || firmware.Version != "1.2.0" {
		t.Errorf("got %v, %v", firmware, err)
	}
	for _, version := range []string{"1.3.0", "1.4.0", "1.5.0"} {
		if _, err := fetchFirmware(server.URL, relay, version); err == nil {
			t.Errorf("%s: expected an error", version)
		}
	}
}

func TestCommand(t *testing.T) {
	relay := &fakeUploader{version: "1.1.0"}
	updater := fakeBus{"relay-controller 5": relay}.updater(t, "")
	run := func(line string) (string, error) {
		var output bytes.Buffer
		err := updater.command(strings.Fields(line), &output)
		return output.String(), err
	}
	for _, test := range []struct{ line, output, version string }{
		{"info relay-controller 5", "version 1.1.0, slot B\n", "1.1.0"},
		{"update relay-controller 5 1.2.0", "", "1.2.0"},
		{"info relay-controller 5", "version 1.2.0, slot B\n", "1.2.0"},
	} {
		if output, err := run(test.line); err != nil || output != test.output || relay.version != test.version {
			t.Errorf("%s: got %q, %v", test.line, output, err)
		}
	}
	relay.trial = true
	if output, _ := run("info relay-controller 5"); output != "version 1.2.0, slot B, on trial\n" {
		t.Errorf("got %q", output)
	}
	relay.version = ""
	file := filepath.Join(t.TempDir(), "test.ota")
	os.WriteFile(file, []byte("no archive"), 0o644)
	for _, line := range []string{"", "info", "info relay-controller 0", "info relay-controller 6", "info relay-controller 5",
		"update relay-controller 5", "erase relay-controller 5", "update relay-controller 5 missing.ota", "update relay-controller 5 " + file} {
		if _, err := run(line); err == nil {
			t.Errorf("%q was accepted", line)
		}
	}
}

func TestMissingBus(t *testing.T) {
	updater := newDeviceUpdater(t.TempDir())
	if updater.HasBus() {
		t.Skip("this computer has a CAN bus")
	}
	device, err := canota.ParseDevice("relay-controller", "5")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := updater.Open(device); err == nil {
		t.Error("a missing bus was opened")
	}
	if _, err := updater.Find(); err == nil {
		t.Error("devices were found on a missing bus")
	}
}
