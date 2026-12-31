package can

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type errorCounter struct {
	atomic.Int64
}

func (c *errorCounter) record(error) {
	c.Add(1)
}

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

func openInTurn(sockets ...*fakeSocket) openSocketFunc {
	return func() (busSocket, error) {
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
	errorCount := &errorCounter{}

	go receive(openInTurn(nil, broken, working), func(message Message) { handled <- message }, errorCount.record, time.Millisecond)

	waitFor(t, handled, 1)
	if errorCount.Load() != 2 || !broken.closed {
		t.Errorf("%d errors were counted", errorCount.Load())
	}
}
