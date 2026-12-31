package mqtt

import (
	"slices"
	"strconv"
	"testing"
)

func TestOutboxKeepsTheLatestStateDuringAnOutage(t *testing.T) {
	box := newOutbox()
	message := func(topic, payload string) outgoingMessage { return outgoingMessage{topic, []byte(payload), false} }
	expect := func(want ...string) {
		t.Helper()
		var got []string
		for len(box.messages) > 0 {
			next := box.next()
			got = append(got, next.topic+" "+string(next.payload))
		}
		if !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	}

	box.add(message("door", "ON"))
	for i := range 2000 {
		box.add(message("counter", strconv.Itoa(i)))
	}
	expect("door ON", "counter 1999")

	box.setConnected(true)
	box.add(message("door", "ON"))
	box.add(message("door", "OFF"))
	expect("door ON", "door OFF")

	box.add(message("counter", "2"))
	box.putBack(message("counter", "1"))
	box.putBack(message("door", "ON"))
	expect("door ON", "counter 2")
}
