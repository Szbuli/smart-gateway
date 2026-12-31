package main

import (
	"slices"
	"sync"
)

type MQTTMessage struct {
	topic   string
	payload []byte
	retain  bool
}

type Outbox struct {
	mutex     sync.Mutex
	changed   *sync.Cond
	messages  []MQTTMessage
	connected bool
}

func newOutbox() *Outbox {
	o := &Outbox{}
	o.changed = sync.NewCond(&o.mutex)
	return o
}

func (o *Outbox) setConnected(connected bool) {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	o.connected = connected
}

func (o *Outbox) add(message MQTTMessage) {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	if !o.connected {
		o.messages = slices.DeleteFunc(o.messages, func(old MQTTMessage) bool { return old.topic == message.topic })
	}
	o.messages = append(o.messages, message)
	o.changed.Signal()
}

func (o *Outbox) next() MQTTMessage {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	for len(o.messages) == 0 {
		o.changed.Wait()
	}
	message := o.messages[0]
	o.messages = slices.Delete(o.messages, 0, 1)
	return message
}

func (o *Outbox) putBack(message MQTTMessage) {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	if !slices.ContainsFunc(o.messages, func(newer MQTTMessage) bool { return newer.topic == message.topic }) {
		o.messages = slices.Insert(o.messages, 0, message)
	}
}
