package main

import (
	"slices"
	"sync"
)

type outgoing struct {
	topic   string
	payload []byte
	retain  bool
}

type outbox struct {
	mutex     sync.Mutex
	changed   *sync.Cond
	messages  []outgoing
	connected bool
}

func newOutbox() *outbox {
	o := &outbox{}
	o.changed = sync.NewCond(&o.mutex)
	return o
}

func (o *outbox) setConnected(connected bool) {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	o.connected = connected
}

func (o *outbox) add(message outgoing) {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	if !o.connected {
		o.messages = slices.DeleteFunc(o.messages, func(old outgoing) bool { return old.topic == message.topic })
	}
	o.messages = append(o.messages, message)
	o.changed.Signal()
}

func (o *outbox) next() outgoing {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	for len(o.messages) == 0 {
		o.changed.Wait()
	}
	message := o.messages[0]
	o.messages = slices.Delete(o.messages, 0, 1)
	return message
}

func (o *outbox) putBack(message outgoing) {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	if !slices.ContainsFunc(o.messages, func(newer outgoing) bool { return newer.topic == message.topic }) {
		o.messages = slices.Insert(o.messages, 0, message)
	}
}
