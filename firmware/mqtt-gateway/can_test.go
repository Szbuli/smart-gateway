package main

import (
	"encoding/binary"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

type fakeSocket struct {
	received chan Message
	sent     chan Message
	sendErr  error
	closed   bool
}

func (s *fakeSocket) receive() (Message, error) {
	message, open := <-s.received
	if !open {
		return Message{}, errors.New("network is down")
	}
	return message, nil
}

func (s *fakeSocket) send(message Message) error {
	if s.sendErr == nil {
		s.sent <- message
	}
	return s.sendErr
}

func (s *fakeSocket) close() {
	s.closed = true
}

func open(sockets ...*fakeSocket) func() (canSocket, error) {
	return func() (canSocket, error) {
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

func waitFor(t *testing.T, messages <-chan Message, deviceID uint16) {
	t.Helper()
	select {
	case message := <-messages:
		if message.DeviceID != deviceID {
			t.Errorf("got device %d, want %d", message.DeviceID, deviceID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout")
	}
}

func TestReceivingContinuesAfterAnError(t *testing.T) {
	broken := &fakeSocket{received: make(chan Message)}
	close(broken.received)
	working := &fakeSocket{received: make(chan Message, 1)}
	working.received <- Message{DeviceID: 1}
	handled := make(chan Message)
	stats := &Stats{}

	go receiveCAN(open(nil, broken, working), func(message Message) { handled <- message }, stats, time.Millisecond)

	waitFor(t, handled, 1)
	if stats.canErrors.Load() != 2 || !broken.closed {
		t.Errorf("%d errors were counted", stats.canErrors.Load())
	}
}

func send(stats *Stats, open func() (canSocket, error), deviceIDs ...uint16) {
	queue := make(chan Message, len(deviceIDs))
	for _, id := range deviceIDs {
		queue <- Message{DeviceID: id}
	}
	close(queue)
	sendCAN(open, queue, stats, nil)
}

func TestCommandsAreNotSentLater(t *testing.T) {
	broken := &fakeSocket{sendErr: errors.New("network is down")}
	working := &fakeSocket{sent: make(chan Message, 10)}
	stats := &Stats{}

	send(stats, open(nil, nil, broken, working), 1, 2, 3, 4, 5)

	waitFor(t, working.sent, 4)
	waitFor(t, working.sent, 5)
	if stats.canErrors.Load() != 3 || !broken.closed || working.closed {
		t.Errorf("%d errors were counted", stats.canErrors.Load())
	}
}

func TestMessageIsRepeatedOnANewSocket(t *testing.T) {
	first := &fakeSocket{sent: make(chan Message, 10)}
	second := &fakeSocket{sent: make(chan Message, 10)}
	stats := &Stats{}
	sockets := open(first, second)

	send(stats, func() (canSocket, error) {
		socket, err := sockets()
		if socket == second {
			return socket, err
		}
		return &failsAfterFirst{fakeSocket: first}, err
	}, 1, 2)

	waitFor(t, first.sent, 1)
	waitFor(t, second.sent, 2)
	if stats.canErrors.Load() != 0 || !first.closed {
		t.Errorf("%d errors were counted", stats.canErrors.Load())
	}
}

type failsAfterFirst struct {
	*fakeSocket
}

func (s *failsAfterFirst) send(message Message) error {
	err := s.fakeSocket.send(message)
	s.sendErr = errors.New("network is down")
	return err
}

func TestUnsentSettingsAreRepeated(t *testing.T) {
	working := &fakeSocket{sent: make(chan Message, 10)}
	var available atomic.Bool
	openSocket := func() (canSocket, error) {
		if !available.Load() {
			return nil, errors.New("no can support")
		}
		return working, nil
	}
	stats := &Stats{}
	queue := make(chan Message)
	retry := make(chan time.Time)
	done := make(chan struct{})
	go func() {
		sendCAN(openSocket, queue, stats, retry)
		close(done)
	}()

	queue <- Message{TopicID: 30, DeviceID: 1, Data: []byte{1}, Setting: true}
	queue <- Message{TopicID: 30, DeviceID: 1, Data: []byte{2}, Setting: true}
	queue <- Message{TopicID: 101, DeviceID: 2}
	retry <- time.Time{}
	retry <- time.Time{}
	available.Store(true)
	retry <- time.Time{}
	retry <- time.Time{}
	close(queue)
	<-done

	if len(working.sent) != 1 {
		t.Fatalf("%d messages were sent", len(working.sent))
	}
	if message := <-working.sent; message.TopicID != 30 || message.Data[0] != 2 {
		t.Errorf("got %v", message)
	}
	if stats.canErrors.Load() != 3 {
		t.Errorf("%d errors were counted", stats.canErrors.Load())
	}
}

func TestSocketStaysOpenWhileTheBusIsBlocked(t *testing.T) {
	blocked := &fakeSocket{sent: make(chan Message, 10)}
	sender := canSender{open: open(blocked)}
	if err := sender.send(Message{}); err != nil {
		t.Fatal(err)
	}
	blocked.sendErr = os.ErrDeadlineExceeded
	if err := sender.send(Message{}); err == nil || blocked.closed {
		t.Errorf("got %v, closed: %v", err, blocked.closed)
	}
}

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
