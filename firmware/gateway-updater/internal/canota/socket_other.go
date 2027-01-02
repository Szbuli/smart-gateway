//go:build !linux

package canota

import (
	"errors"
	"time"
)

type socketBus struct{ Bus }

var errNotSupported = errors.New("CAN works only on Linux")

func OpenBus(string, Device) (*socketBus, error) { return nil, errNotSupported }

func (b *socketBus) Close() error { return errNotSupported }

func FindDevices(string, time.Duration) ([]Device, error) { return nil, errNotSupported }
