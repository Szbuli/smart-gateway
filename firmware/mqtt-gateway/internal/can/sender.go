package can

import (
	"errors"
	"os"
	"time"
)

type deviceTopic struct {
	topicID, deviceID uint16
}

type Sender struct {
	open    openSocketFunc
	onError func(error)
	socket  busSocket
	unsent  map[deviceTopic]Message
}

func NewSender(interfaceName string, onError func(error)) *Sender {
	return newSender(func() (busSocket, error) { return openSender(interfaceName) }, onError)
}

func newSender(open openSocketFunc, onError func(error)) *Sender {
	return &Sender{open: open, onError: onError, unsent: map[deviceTopic]Message{}}
}

func (s *Sender) Run(queue <-chan Message, retryTicks <-chan time.Time) {
	for {
		select {
		case message, open := <-queue:
			if !open {
				return
			}
			s.sendFromQueue(message)
		case <-retryTicks:
			s.retryUnsent()
		}
	}
}

func (s *Sender) sendFromQueue(message Message) {
	key := deviceTopic{message.TopicID, message.DeviceID}
	delete(s.unsent, key)
	if err := s.send(message); err != nil {
		s.onError(err)
		if message.RetryUntilSent {
			s.unsent[key] = message
		}
	}
}

func (s *Sender) retryUnsent() {
	for key, message := range s.unsent {
		if s.send(message) != nil {
			return
		}
		delete(s.unsent, key)
	}
}

func (s *Sender) send(message Message) error {
	if s.socket == nil {
		return s.sendOnNewSocket(message)
	}
	err := s.socket.send(message)
	if err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		return err
	}
	s.socket.close()
	s.socket = nil
	return s.sendOnNewSocket(message)
}

func (s *Sender) sendOnNewSocket(message Message) error {
	socket, err := s.open()
	if err != nil {
		return err
	}
	if err := socket.send(message); err != nil {
		socket.close()
		return err
	}
	s.socket = socket
	return nil
}
