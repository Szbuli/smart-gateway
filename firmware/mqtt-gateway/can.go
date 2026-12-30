package main

import (
	"encoding/binary"
	"errors"
	"log"
	"os"
	"time"
)

const (
	canFrameSize = 16
	canMaxData   = 8
	canExtended  = 0x80000000
	canIDMask    = 0x1FFFFFFF
)

type Message struct {
	TopicID, DeviceID uint16
	Data              []byte
	Setting           bool
}

func (m Message) frame() [canFrameSize]byte {
	var frame [canFrameSize]byte
	binary.NativeEndian.PutUint32(frame[:], uint32(m.TopicID)<<16|uint32(m.DeviceID)|canExtended)
	frame[4] = byte(copy(frame[8:], m.Data))
	return frame
}

func parseFrame(frame [canFrameSize]byte) Message {
	id := binary.NativeEndian.Uint32(frame[:]) & canIDMask
	size := min(frame[4], canMaxData)
	return Message{TopicID: uint16(id >> 16), DeviceID: uint16(id), Data: frame[8 : 8+size]}
}

type canSocket interface {
	receive() (Message, error)
	send(Message) error
	close()
}

func receiveCAN(open func() (canSocket, error), handle func(Message), stats *Stats, delay time.Duration) {
	for {
		canFailed(stats, receiveUntilError(open, handle))
		time.Sleep(delay)
	}
}

func receiveUntilError(open func() (canSocket, error), handle func(Message)) error {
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

type canSender struct {
	open   func() (canSocket, error)
	socket canSocket
}

func (s *canSender) send(message Message) error {
	if s.socket != nil {
		err := s.socket.send(message)
		if err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			return err
		}
		s.socket.close()
		s.socket = nil
	}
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

func sendCAN(open func() (canSocket, error), queue <-chan Message, stats *Stats, retry <-chan time.Time) {
	type address struct{ topicID, deviceID uint16 }
	unsentSettings := map[address]Message{}
	sender := canSender{open: open}
	for {
		select {
		case message, open := <-queue:
			if !open {
				return
			}
			err := sender.send(message)
			delete(unsentSettings, address{message.TopicID, message.DeviceID})
			if err != nil {
				canFailed(stats, err)
				if message.Setting {
					unsentSettings[address{message.TopicID, message.DeviceID}] = message
				}
			}
		case <-retry:
			for key, message := range unsentSettings {
				if sender.send(message) != nil {
					break
				}
				delete(unsentSettings, key)
			}
		}
	}
}

func canFailed(stats *Stats, err error) {
	log.Printf("CAN error: %v", err)
	stats.canErrors.Add(1)
}
