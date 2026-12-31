package can

import (
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func sendDevices(errorCount *errorCounter, open openSocketFunc, deviceIDs ...uint16) {
	queue := make(chan Message, len(deviceIDs))
	for _, id := range deviceIDs {
		queue <- Message{DeviceID: id}
	}
	close(queue)
	newSender(open, errorCount.record).Run(queue, nil)
}

func TestCommandsAreNotSentLater(t *testing.T) {
	broken := &fakeSocket{sendErr: errors.New("network is down")}
	working := &fakeSocket{sent: make(chan Message, 10)}
	errorCount := &errorCounter{}

	sendDevices(errorCount, openInTurn(nil, nil, broken, working), 1, 2, 3, 4, 5)

	waitFor(t, working.sent, 4)
	waitFor(t, working.sent, 5)
	if errorCount.Load() != 3 || !broken.closed || working.closed {
		t.Errorf("%d errors were counted", errorCount.Load())
	}
}

func TestMessageIsRepeatedOnANewSocket(t *testing.T) {
	first := &fakeSocket{sent: make(chan Message, 10)}
	second := &fakeSocket{sent: make(chan Message, 10)}
	errorCount := &errorCounter{}
	sockets := openInTurn(first, second)

	sendDevices(errorCount, func() (busSocket, error) {
		socket, err := sockets()
		if socket == second {
			return socket, err
		}
		return &failsAfterFirst{fakeSocket: first}, err
	}, 1, 2)

	waitFor(t, first.sent, 1)
	waitFor(t, second.sent, 2)
	if errorCount.Load() != 0 || !first.closed {
		t.Errorf("%d errors were counted", errorCount.Load())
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
	openSocket := func() (busSocket, error) {
		if !available.Load() {
			return nil, errors.New("no can support")
		}
		return working, nil
	}
	errorCount := &errorCounter{}
	queue := make(chan Message)
	retry := make(chan time.Time)
	done := make(chan struct{})
	go func() {
		newSender(openSocket, errorCount.record).Run(queue, retry)
		close(done)
	}()

	queue <- Message{TopicID: 30, DeviceID: 1, Data: []byte{1}, RetryUntilSent: true}
	queue <- Message{TopicID: 30, DeviceID: 1, Data: []byte{2}, RetryUntilSent: true}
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
	if errorCount.Load() != 3 {
		t.Errorf("%d errors were counted", errorCount.Load())
	}
}

func TestSocketStaysOpenWhileTheBusIsBlocked(t *testing.T) {
	blocked := &fakeSocket{sent: make(chan Message, 10)}
	sender := newSender(openInTurn(blocked), func(error) {})
	if err := sender.send(Message{}); err != nil {
		t.Fatal(err)
	}
	blocked.sendErr = os.ErrDeadlineExceeded
	if err := sender.send(Message{}); err == nil || blocked.closed {
		t.Errorf("got %v, closed: %v", err, blocked.closed)
	}
}
