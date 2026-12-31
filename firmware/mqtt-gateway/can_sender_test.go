package main

import (
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func sendDevices(stats *Stats, open openSocketFunc, deviceIDs ...uint16) {
	queue := make(chan CANMessage, len(deviceIDs))
	for _, id := range deviceIDs {
		queue <- CANMessage{deviceID: id}
	}
	close(queue)
	newCANSender(open, stats).run(queue, nil)
}

func TestCommandsAreNotSentLater(t *testing.T) {
	broken := &fakeSocket{sendErr: errors.New("network is down")}
	working := &fakeSocket{sent: make(chan CANMessage, 10)}
	stats := &Stats{}

	sendDevices(stats, openInTurn(nil, nil, broken, working), 1, 2, 3, 4, 5)

	waitFor(t, working.sent, 4)
	waitFor(t, working.sent, 5)
	if stats.canErrors.Load() != 3 || !broken.closed || working.closed {
		t.Errorf("%d errors were counted", stats.canErrors.Load())
	}
}

func TestMessageIsRepeatedOnANewSocket(t *testing.T) {
	first := &fakeSocket{sent: make(chan CANMessage, 10)}
	second := &fakeSocket{sent: make(chan CANMessage, 10)}
	stats := &Stats{}
	sockets := openInTurn(first, second)

	sendDevices(stats, func() (CANSocket, error) {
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

func (s *failsAfterFirst) send(message CANMessage) error {
	err := s.fakeSocket.send(message)
	s.sendErr = errors.New("network is down")
	return err
}

func TestUnsentSettingsAreRepeated(t *testing.T) {
	working := &fakeSocket{sent: make(chan CANMessage, 10)}
	var available atomic.Bool
	openSocket := func() (CANSocket, error) {
		if !available.Load() {
			return nil, errors.New("no can support")
		}
		return working, nil
	}
	stats := &Stats{}
	queue := make(chan CANMessage)
	retry := make(chan time.Time)
	done := make(chan struct{})
	go func() {
		newCANSender(openSocket, stats).run(queue, retry)
		close(done)
	}()

	queue <- CANMessage{topicID: 30, deviceID: 1, data: []byte{1}, retryUntilSent: true}
	queue <- CANMessage{topicID: 30, deviceID: 1, data: []byte{2}, retryUntilSent: true}
	queue <- CANMessage{topicID: 101, deviceID: 2}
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
	if message := <-working.sent; message.topicID != 30 || message.data[0] != 2 {
		t.Errorf("got %v", message)
	}
	if stats.canErrors.Load() != 3 {
		t.Errorf("%d errors were counted", stats.canErrors.Load())
	}
}

func TestSocketStaysOpenWhileTheBusIsBlocked(t *testing.T) {
	blocked := &fakeSocket{sent: make(chan CANMessage, 10)}
	sender := newCANSender(openInTurn(blocked), &Stats{})
	if err := sender.send(CANMessage{}); err != nil {
		t.Fatal(err)
	}
	blocked.sendErr = os.ErrDeadlineExceeded
	if err := sender.send(CANMessage{}); err == nil || blocked.closed {
		t.Errorf("got %v, closed: %v", err, blocked.closed)
	}
}
