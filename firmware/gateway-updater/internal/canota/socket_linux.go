package canota

import (
	"encoding/binary"
	"errors"
	"net"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

const (
	frameSize   = 16
	topicMask   = 0x1FFF << 16
	sendTimeout = 2 * time.Second
)

type socketBus struct {
	file   *os.File
	device Device
}

func OpenBus(interfaceName string, device Device) (*socketBus, error) {
	reply := unix.CanFilter{
		Id:   canID(device.Type.firstTopic+replyTopic, device.ID),
		Mask: unix.CAN_EFF_FLAG | unix.CAN_RTR_FLAG | unix.CAN_EFF_MASK,
	}
	file, err := openSocket(interfaceName, []unix.CanFilter{reply})
	if err != nil {
		return nil, err
	}
	return &socketBus{file, device}, nil
}

func canID(topic, device uint16) uint32 {
	return uint32(topic)<<16 | uint32(device) | unix.CAN_EFF_FLAG
}

func openSocket(interfaceName string, filters []unix.CanFilter) (*os.File, error) {
	networkInterface, err := net.InterfaceByName(interfaceName)
	if err != nil {
		return nil, err
	}
	fd, err := unix.Socket(unix.AF_CAN, unix.SOCK_RAW|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, unix.CAN_RAW)
	if err != nil {
		return nil, os.NewSyscallError("socket", err)
	}
	// without loopback mqtt-gateway does not see the frames of the update
	err = errors.Join(
		unix.SetsockoptInt(fd, unix.SOL_CAN_RAW, unix.CAN_RAW_LOOPBACK, 0),
		unix.SetsockoptCanRawFilter(fd, unix.SOL_CAN_RAW, unix.CAN_RAW_FILTER, filters),
		unix.Bind(fd, &unix.SockaddrCAN{Ifindex: networkInterface.Index}))
	if err != nil {
		unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), interfaceName), nil
}

func (b *socketBus) Send(topic uint16, data []byte) error {
	var frame [frameSize]byte
	binary.NativeEndian.PutUint32(frame[:], canID(b.device.Type.firstTopic+topic, b.device.ID))
	frame[4] = byte(len(data))
	copy(frame[8:], data)
	deadline := time.Now().Add(sendTimeout)
	if err := b.file.SetWriteDeadline(deadline); err != nil {
		return err
	}
	for {
		_, err := b.file.Write(frame[:])
		if !errors.Is(err, unix.ENOBUFS) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (b *socketBus) Receive(timeout time.Duration) ([]byte, error) {
	_, data, err := receive(b.file, time.Now().Add(max(timeout, time.Millisecond)))
	return data, err
}

func (b *socketBus) Close() error {
	return b.file.Close()
}

func receive(file *os.File, deadline time.Time) (id uint32, data []byte, err error) {
	if err := file.SetReadDeadline(deadline); err != nil {
		return 0, nil, err
	}
	var frame [frameSize]byte
	if _, err := file.Read(frame[:]); err != nil {
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return 0, nil, nil
		}
		return 0, nil, err
	}
	return binary.NativeEndian.Uint32(frame[:]), frame[8 : 8+min(frame[4], 8)], nil
}

// FindDevices listens for the heartbeat of the devices.
func FindDevices(interfaceName string, duration time.Duration) ([]Device, error) {
	types := map[uint32]DeviceType{}
	var filters []unix.CanFilter
	for _, deviceType := range deviceTypes {
		id := canID(deviceType.heartbeatTopic, 0)
		types[id] = deviceType
		filters = append(filters, unix.CanFilter{Id: id, Mask: topicMask | unix.CAN_EFF_FLAG | unix.CAN_RTR_FLAG})
	}
	file, err := openSocket(interfaceName, filters)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	found := map[Device]bool{}
	deadline := time.Now().Add(duration)
	for {
		id, data, err := receive(file, deadline)
		if err != nil {
			return nil, err
		}
		if data == nil {
			return sortedDevices(found), nil
		}
		found[Device{types[id&^0xFFFF], uint16(id)}] = true
	}
}
