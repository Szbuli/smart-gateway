package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/Szbuli/smarthome/firmware/gateway-updater/internal/canota"
)

var errUsage = errors.New(`usage:
  gateway-updater can info <type> <device ID>                       show the running firmware
  gateway-updater can update <type> <device ID> <version or file>   install a release or a package`)

func (u *DeviceUpdater) command(args []string, output io.Writer) error {
	if len(args) < 3 {
		return errUsage
	}
	device, err := canota.ParseDevice(args[1], args[2])
	if err != nil {
		return err
	}
	uploader, err := u.Open(device)
	if err != nil {
		return err
	}
	defer uploader.Close()

	switch {
	case args[0] == "info" && len(args) == 3:
		info, err := uploader.Info()
		if err != nil {
			return err
		}
		trial := ""
		if info.OnTrial {
			trial = ", on trial"
		}
		fmt.Fprintf(output, "version %s, slot %c%s\n", info.Version, 'A'+rune(info.Slot), trial)
		return nil
	case args[0] == "update" && len(args) == 4:
		firmware, err := u.firmware(device.Type, args[3])
		if err != nil {
			return err
		}
		return uploader.Update(firmware)
	}
	return errUsage
}

func (u *DeviceUpdater) firmware(deviceType canota.DeviceType, source string) (canota.Package, error) {
	if versionPattern.MatchString(source) {
		return u.Fetch(deviceType, source)
	}
	content, err := os.ReadFile(source)
	if err != nil {
		return canota.Package{}, err
	}
	return canota.ReadPackage(content)
}
