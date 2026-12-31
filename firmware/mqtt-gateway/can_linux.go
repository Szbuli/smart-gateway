package main

import (
	"io"
	"net"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

const (
	canSendBuffer  = 1
	canSendTimeout = time.Second
)

type LinuxCANSocket struct {
	file *os.File
}

func openCANReceiver() (CANSocket, error) {
	return openCAN(0, func(int) error { return nil })
}

func openCANSender(name string) (CANSocket, error) {
	networkInterface, err := net.InterfaceByName(name)
	if err != nil {
		return nil, err
	}
	return openCAN(networkInterface.Index, func(fd int) error {
		if err := unix.SetsockoptCanRawFilter(fd, unix.SOL_CAN_RAW, unix.CAN_RAW_FILTER, nil); err != nil {
			return err
		}
		if err := unix.SetsockoptInt(fd, unix.SOL_CAN_RAW, unix.CAN_RAW_LOOPBACK, 0); err != nil {
			return err
		}
		return limitSendBuffer(fd)
	})
}

func limitSendBuffer(fd int) error {
	return unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_SNDBUF, canSendBuffer)
}

func openCAN(index int, configure func(fd int) error) (CANSocket, error) {
	fd, err := unix.Socket(unix.AF_CAN, unix.SOCK_RAW|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, unix.CAN_RAW)
	if err != nil {
		return nil, os.NewSyscallError("socket", err)
	}
	if err := configure(fd); err != nil {
		unix.Close(fd)
		return nil, os.NewSyscallError("setsockopt", err)
	}
	if err := unix.Bind(fd, &unix.SockaddrCAN{Ifindex: index}); err != nil {
		unix.Close(fd)
		return nil, os.NewSyscallError("bind", err)
	}
	return LinuxCANSocket{os.NewFile(uintptr(fd), "can")}, nil
}

func (s LinuxCANSocket) receive() (CANMessage, error) {
	var frame [canFrameSize]byte
	if _, err := io.ReadFull(s.file, frame[:]); err != nil {
		return CANMessage{}, err
	}
	return parseFrame(frame), nil
}

func (s LinuxCANSocket) send(message CANMessage) error {
	if err := s.file.SetWriteDeadline(time.Now().Add(canSendTimeout)); err != nil {
		return err
	}
	frame := message.frame()
	_, err := s.file.Write(frame[:])
	return err
}

func (s LinuxCANSocket) close() {
	s.file.Close()
}
