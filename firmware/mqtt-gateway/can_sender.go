package main

import (
	"errors"
	"os"
	"time"
)

type canAddress struct {
	topicID, deviceID uint16
}

type CANSender struct {
	open   openSocketFunc
	stats  *Stats
	socket CANSocket
	unsent map[canAddress]CANMessage
}

func newCANSender(open openSocketFunc, stats *Stats) *CANSender {
	return &CANSender{open: open, stats: stats, unsent: map[canAddress]CANMessage{}}
}

func (s *CANSender) run(queue <-chan CANMessage, retryTicks <-chan time.Time) {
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

func (s *CANSender) sendFromQueue(message CANMessage) {
	address := canAddress{message.topicID, message.deviceID}
	delete(s.unsent, address)
	if err := s.send(message); err != nil {
		s.stats.recordCANError(err)
		if message.retryUntilSent {
			s.unsent[address] = message
		}
	}
}

func (s *CANSender) retryUnsent() {
	for address, message := range s.unsent {
		if s.send(message) != nil {
			return
		}
		delete(s.unsent, address)
	}
}

func (s *CANSender) send(message CANMessage) error {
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

func (s *CANSender) sendOnNewSocket(message CANMessage) error {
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
