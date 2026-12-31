package can

import (
	"encoding/binary"
	"testing"
)

func TestFrame(t *testing.T) {
	frame := Message{TopicID: 15, DeviceID: 5, Data: []byte{1, 2}}.frame()
	if id := binary.NativeEndian.Uint32(frame[:]); id != 0x800F0005 {
		t.Errorf("the ID is %08X", id)
	}
	if string(frame[4:]) != "\x02\x00\x00\x00\x01\x02\x00\x00\x00\x00\x00\x00" {
		t.Errorf("got % X", frame)
	}
	message := parseFrame(frame)
	if message.TopicID != 15 || message.DeviceID != 5 || string(message.Data) != "\x01\x02" {
		t.Errorf("got %v", message)
	}
}
