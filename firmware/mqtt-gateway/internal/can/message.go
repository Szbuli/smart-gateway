package can

import "encoding/binary"

const (
	frameSize    = 16
	maxData      = 8
	extendedFlag = 0x80000000
	idMask       = 0x1FFFFFFF
)

type Message struct {
	TopicID, DeviceID uint16
	Data              []byte
	RetryUntilSent    bool
}

func (m Message) frame() [frameSize]byte {
	var frame [frameSize]byte
	binary.NativeEndian.PutUint32(frame[:], uint32(m.TopicID)<<16|uint32(m.DeviceID)|extendedFlag)
	frame[4] = byte(copy(frame[8:], m.Data))
	return frame
}

func parseFrame(frame [frameSize]byte) Message {
	id := binary.NativeEndian.Uint32(frame[:]) & idMask
	size := min(frame[4], maxData)
	return Message{TopicID: uint16(id >> 16), DeviceID: uint16(id), Data: frame[8 : 8+size]}
}
