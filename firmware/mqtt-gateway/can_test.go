package main

import (
	"encoding/binary"
	"errors"
	"testing"
	"time"
)

type fakeSocket struct {
	received chan CANMessage
	sent     chan CANMessage
	sendErr  error
	closed   bool
}

func (s *fakeSocket) receive() (CANMessage, error) {
	message, open := <-s.received
	if !open {
		return CANMessage{}, errors.New("network is down")
	}
	return message, nil
}

func (s *fakeSocket) send(message CANMessage) error {
	if s.sendErr == nil {
		s.sent <- message
	}
	return s.sendErr
}

func (s *fakeSocket) close() {
	s.closed = true
}

func openInTurn(sockets ...*fakeSocket) openSocketFunc {
	return func() (CANSocket, error) {
		if len(sockets) == 0 {
			select {}
		}
		socket := sockets[0]
		sockets = sockets[1:]
		if socket == nil {
			return nil, errors.New("no can support")
		}
		return socket, nil
	}
}

func waitFor(t *testing.T, messages <-chan CANMessage, deviceID uint16) {
	t.Helper()
	select {
	case message := <-messages:
		if message.deviceID != deviceID {
			t.Errorf("got device %d, want %d", message.deviceID, deviceID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout")
	}
}

func TestReceivingContinuesAfterAnError(t *testing.T) {
	broken := &fakeSocket{received: make(chan CANMessage)}
	close(broken.received)
	working := &fakeSocket{received: make(chan CANMessage, 1)}
	working.received <- CANMessage{deviceID: 1}
	handled := make(chan CANMessage)
	stats := &Stats{}

	go receiveCAN(openInTurn(nil, broken, working), func(message CANMessage) { handled <- message }, stats, time.Millisecond)

	waitFor(t, handled, 1)
	if stats.canErrors.Load() != 2 || !broken.closed {
		t.Errorf("%d errors were counted", stats.canErrors.Load())
	}
}

func TestFrame(t *testing.T) {
	frame := CANMessage{topicID: 15, deviceID: 5, data: []byte{1, 2}}.frame()
	if id := binary.NativeEndian.Uint32(frame[:]); id != 0x800F0005 {
		t.Errorf("the ID is %08X", id)
	}
	if string(frame[4:]) != "\x02\x00\x00\x00\x01\x02\x00\x00\x00\x00\x00\x00" {
		t.Errorf("got % X", frame)
	}
	message := parseFrame(frame)
	if message.topicID != 15 || message.deviceID != 5 || string(message.data) != "\x01\x02" {
		t.Errorf("got %v", message)
	}
}
