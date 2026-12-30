//go:build !linux

package main

import "errors"

var errNoCAN = errors.New("CAN needs Linux")

func openCANReceiver() (canSocket, error) {
	return nil, errNoCAN
}

func openCANSender(string) (canSocket, error) {
	return nil, errNoCAN
}
