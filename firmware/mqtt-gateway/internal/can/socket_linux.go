package can

import (
	"io"
	"net"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

const (
	sendBuffer  = 1
	sendTimeout = time.Second
)

type linuxSocket struct {
	file *os.File
}

func openReceiver() (busSocket, error) {
	return openSocket(0, func(int) error { return nil })
}

func openSender(name string) (busSocket, error) {
	networkInterface, err := net.InterfaceByName(name)
	if err != nil {
		return nil, err
	}
	return openSocket(networkInterface.Index, func(fd int) error {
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
	return unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_SNDBUF, sendBuffer)
}

func openSocket(index int, configure func(fd int) error) (busSocket, error) {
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
	return linuxSocket{os.NewFile(uintptr(fd), "can")}, nil
}

func (s linuxSocket) receive() (Message, error) {
	var frame [frameSize]byte
	if _, err := io.ReadFull(s.file, frame[:]); err != nil {
		return Message{}, err
	}
	return parseFrame(frame), nil
}

func (s linuxSocket) send(message Message) error {
	if err := s.file.SetWriteDeadline(time.Now().Add(sendTimeout)); err != nil {
		return err
	}
	frame := message.frame()
	_, err := s.file.Write(frame[:])
	return err
}

func (s linuxSocket) close() {
	s.file.Close()
}
