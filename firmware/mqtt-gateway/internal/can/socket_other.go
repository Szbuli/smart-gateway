//go:build !linux

package can

import "errors"

var errNoCAN = errors.New("CAN needs Linux")

func openReceiver() (busSocket, error) {
	return nil, errNoCAN
}

func openSender(string) (busSocket, error) {
	return nil, errNoCAN
}
