//go:build !linux

package main

import "errors"

var errNoCAN = errors.New("CAN needs Linux")

func openCANReceiver() (CANSocket, error) {
	return nil, errNoCAN
}

func openCANSender(string) (CANSocket, error) {
	return nil, errNoCAN
}
