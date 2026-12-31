package mqtt

import (
	"slices"
	"sync"
)

type outgoingMessage struct {
	topic   string
	payload []byte
	retain  bool
}

type outbox struct {
	mutex     sync.Mutex
	changed   *sync.Cond
	messages  []outgoingMessage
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

func (o *outbox) add(message outgoingMessage) {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	if !o.connected {
		o.messages = slices.DeleteFunc(o.messages, func(old outgoingMessage) bool { return old.topic == message.topic })
	}
	o.messages = append(o.messages, message)
	o.changed.Signal()
}

func (o *outbox) next() outgoingMessage {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	for len(o.messages) == 0 {
		o.changed.Wait()
	}
	message := o.messages[0]
	o.messages = slices.Delete(o.messages, 0, 1)
	return message
}

func (o *outbox) putBack(message outgoingMessage) {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	if !slices.ContainsFunc(o.messages, func(newer outgoingMessage) bool { return newer.topic == message.topic }) {
		o.messages = slices.Insert(o.messages, 0, message)
	}
}
