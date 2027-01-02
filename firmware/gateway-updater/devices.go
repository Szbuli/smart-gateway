package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/Szbuli/smarthome/firmware/gateway-updater/internal/canota"
)

const (
	canInterface         = "can0"
	firmwareURL          = "https://github.com/Szbuli/smarthome/releases/download"
	rejectedFirmwareFile = "can-firmware.rejected"
	// every device sends a heartbeat in 30 seconds
	heartbeatTime = 70 * time.Second
)

var versionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

type Uploader interface {
	Info() (canota.Info, error)
	Update(canota.Package) error
	Close() error
}

type DeviceUpdater struct {
	Dir    string
	HasBus func() bool
	Find   func() ([]canota.Device, error)
	Open   func(canota.Device) (Uploader, error)
	Fetch  func(deviceType canota.DeviceType, version string) (canota.Package, error)
}

func newDeviceUpdater(dir string) *DeviceUpdater {
	return &DeviceUpdater{
		Dir: dir,
		HasBus: func() bool {
			_, err := net.InterfaceByName(canInterface)
			return err == nil
		},
		Find: func() ([]canota.Device, error) { return canota.FindDevices(canInterface, heartbeatTime) },
		Open: openDevice,
		Fetch: func(t canota.DeviceType, version string) (canota.Package, error) {
			return fetchFirmware(firmwareURL, t, version)
		},
	}
}

type busUploader struct {
	canota.Uploader
	close func() error
}

func (u busUploader) Close() error { return u.close() }

func openDevice(device canota.Device) (Uploader, error) {
	bus, err := canota.OpenBus(canInterface, device)
	if err != nil {
		return nil, err
	}
	return &busUploader{canota.Uploader{Bus: bus, Clock: canota.SystemClock{}, Log: log.Printf}, bus.Close}, nil
}

func fetchFirmware(baseURL string, deviceType canota.DeviceType, version string) (canota.Package, error) {
	content, err := download(fmt.Sprintf("%s/%[2]s-v%[3]s/%[2]s-%[3]s.ota", baseURL, deviceType.Name, version))
	if err != nil {
		return canota.Package{}, err
	}
	firmware, err := canota.ReadPackage(content)
	if err != nil {
		return canota.Package{}, err
	}
	if firmware.Name != deviceType.Name || firmware.Version != version || firmware.DeviceType != deviceType.ID {
		return canota.Package{}, fmt.Errorf("the package contains %s %s", firmware.Name, firmware.Version)
	}
	return firmware, nil
}

func (u *DeviceUpdater) Run() Result {
	versions, err := u.versions()
	if err != nil {
		return failed("cannot read the versions of the firmware", err)
	}
	if len(versions) == 0 || !u.HasBus() {
		return Result{StateCurrent, "nothing to update"}
	}
	devices, err := u.Find()
	if err != nil {
		return failed("cannot use the CAN bus", err)
	}
	log.Printf("devices on the CAN bus: %v", devices)

	var updated, problems []string
	for _, device := range devices {
		version, found := versions[device.Type.Name]
		if !found {
			continue
		}
		installed, err := u.install(device, version)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", device, err))
		} else if installed {
			updated = append(updated, fmt.Sprintf("%s: %s", device, version))
		}
	}
	switch {
	case len(problems) > 0:
		return Result{StateFailed, strings.Join(append(problems, updated...), "; ")}
	case len(updated) > 0:
		return Result{StateUpdated, strings.Join(updated, "; ")}
	}
	return Result{StateCurrent, "nothing to update"}
}

func (u *DeviceUpdater) versions() (map[string]string, error) {
	content, err := os.ReadFile(filepath.Join(u.Dir, serviceFiles.current))
	if err != nil {
		return nil, err
	}
	var compose struct {
		Versions map[string]string `yaml:"x-can-firmware"`
	}
	if err := yaml.Unmarshal(content, &compose); err != nil {
		return nil, err
	}
	for name, version := range compose.Versions {
		if _, err := canota.TypeByName(name); err != nil {
			return nil, err
		}
		if !versionPattern.MatchString(version) {
			return nil, fmt.Errorf("%s: %q is not a version", name, version)
		}
	}
	return compose.Versions, nil
}

func (u *DeviceUpdater) install(device canota.Device, version string) (bool, error) {
	uploader, err := u.Open(device)
	if err != nil {
		return false, err
	}
	defer uploader.Close()
	info, err := uploader.Info()
	if err != nil {
		return false, err
	}
	if info.Version == version {
		return false, nil
	}
	rejected, err := u.rejected()
	if err != nil {
		return false, err
	}
	if rejected[device.Type.Name] == version {
		return false, fmt.Errorf("version %s failed here before", version)
	}
	firmware, err := u.Fetch(device.Type, version)
	if err != nil {
		return false, err
	}
	log.Printf("updating %s", device)
	err = uploader.Update(firmware)
	if errors.Is(err, canota.ErrRejected) {
		rejected[device.Type.Name] = version
		err = errors.Join(err, u.saveRejected(rejected))
	}
	return err == nil, err
}

func (u *DeviceUpdater) rejected() (map[string]string, error) {
	versions := map[string]string{}
	content, err := os.ReadFile(filepath.Join(u.Dir, rejectedFirmwareFile))
	if errors.Is(err, fs.ErrNotExist) {
		return versions, nil
	}
	if err != nil {
		return nil, err
	}
	return versions, json.Unmarshal(content, &versions)
}

func (u *DeviceUpdater) saveRejected(versions map[string]string) error {
	content, err := json.Marshal(versions)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(u.Dir, rejectedFirmwareFile), content, 0o644)
}
