package main

import (
	"encoding/binary"
	"time"
)

const (
	canFrameSize = 16
	canMaxData   = 8
	canExtended  = 0x80000000
	canIDMask    = 0x1FFFFFFF
)

type CANMessage struct {
	topicID, deviceID uint16
	data              []byte
	retryUntilSent    bool
}

func (m CANMessage) frame() [canFrameSize]byte {
	var frame [canFrameSize]byte
	binary.NativeEndian.PutUint32(frame[:], uint32(m.topicID)<<16|uint32(m.deviceID)|canExtended)
	frame[4] = byte(copy(frame[8:], m.data))
	return frame
}

func parseFrame(frame [canFrameSize]byte) CANMessage {
	id := binary.NativeEndian.Uint32(frame[:]) & canIDMask
	size := min(frame[4], canMaxData)
	return CANMessage{topicID: uint16(id >> 16), deviceID: uint16(id), data: frame[8 : 8+size]}
}

type CANSocket interface {
	receive() (CANMessage, error)
	send(CANMessage) error
	close()
}

type openSocketFunc func() (CANSocket, error)

func receiveCAN(open openSocketFunc, handle func(CANMessage), stats *Stats, reconnectDelay time.Duration) {
	for {
		stats.recordCANError(receiveUntilError(open, handle))
		time.Sleep(reconnectDelay)
	}
}

func receiveUntilError(open openSocketFunc, handle func(CANMessage)) error {
	socket, err := open()
	if err != nil {
		return err
	}
	defer socket.close()
	for {
		message, err := socket.receive()
		if err != nil {
			return err
		}
		handle(message)
	}
}
