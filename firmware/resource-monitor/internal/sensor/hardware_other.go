//go:build !linux

package sensor

import "errors"

func diskUsage(string) (float64, error) {
	return 0, errors.ErrUnsupported
}

func openTamperPin(func()) (inputPin, error) {
	return nil, errors.ErrUnsupported
}
