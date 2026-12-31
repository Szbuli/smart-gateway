package sensor

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type fakePin struct {
	mutex              sync.Mutex
	value              int
	readError, openErr error
	closed             bool
	onEdge             func()
}

func (p *fakePin) open(onEdge func()) (inputPin, error) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	p.onEdge = onEdge
	return p, p.openErr
}

func (p *fakePin) Value() (int, error) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return p.value, p.readError
}

func (p *fakePin) Close() error {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	p.closed = true
	return nil
}

func (p *fakePin) isClosed() bool {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return p.closed
}

func (p *fakePin) set(value int) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	p.value = value
}

func (p *fakePin) setWithEdge(value int) {
	p.set(value)
	p.mutex.Lock()
	defer p.mutex.Unlock()
	p.onEdge()
}

func (p *fakePin) fail(readError, openErr error) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	p.readError, p.openErr = readError, openErr
}

func watchTamper(t *testing.T, test func(pin *fakePin, states <-chan TamperState)) {
	synctest.Test(t, func(t *testing.T) {
		pin := &fakePin{value: 1}
		tamper := &Tamper{openPin: pin.open}
		ctx, cancel := context.WithCancel(t.Context())
		states := make(chan TamperState)
		stopped := make(chan struct{})
		go func() {
			tamper.Watch(ctx, states)
			close(stopped)
		}()
		test(pin, states)
		cancel()
		<-stopped
	})
}

func expectState(t *testing.T, states <-chan TamperState, want TamperState, within time.Duration) {
	t.Helper()
	select {
	case got := <-states:
		if got != want {
			t.Errorf("state is %q, expected %q", got, want)
		}
	case <-time.After(within):
		t.Fatalf("no state within %s", within)
	}
}

func expectNoState(t *testing.T, states <-chan TamperState) {
	t.Helper()
	select {
	case got := <-states:
		t.Errorf("unexpected state %q", got)
	case <-time.After(time.Hour):
	}
}

func TestTamper(t *testing.T) {
	watchTamper(t, func(pin *fakePin, states <-chan TamperState) {
		expectState(t, states, TamperClosed, time.Millisecond)
		expectNoState(t, states)

		pin.setWithEdge(0)
		expectState(t, states, TamperOpened, time.Millisecond)
		expectNoState(t, states)

		pin.setWithEdge(0)
		expectNoState(t, states)

		pin.setWithEdge(1)
		expectState(t, states, TamperClosed, time.Millisecond)
		pin.set(0)
		expectState(t, states, TamperOpened, 2*tamperCheckDelay)
		if pin.isClosed() {
			t.Error("the pin was closed")
		}
	})
}

func TestTamperRecovers(t *testing.T) {
	watchTamper(t, func(pin *fakePin, states <-chan TamperState) {
		expectState(t, states, TamperClosed, time.Millisecond)
		pin.fail(errors.New("read failed"), errors.New("pin is reserved"))
		pin.setWithEdge(1)
		expectState(t, states, TamperUnknown, time.Minute)
		expectState(t, states, TamperUnknown, 2*tamperRestartDelay)
		if !pin.isClosed() {
			t.Error("the pin was not closed")
		}
		pin.set(0)
		pin.fail(nil, nil)
		expectState(t, states, TamperOpened, 2*tamperRestartDelay)
	})
}

func TestRepeatedErrorIsLoggedOnce(t *testing.T) {
	var output bytes.Buffer
	log.SetOutput(&output)
	defer log.SetOutput(os.Stderr)
	watchTamper(t, func(pin *fakePin, states <-chan TamperState) {
		expectState(t, states, TamperClosed, time.Millisecond)
		for range 2 {
			pin.fail(errors.New("read failed"), nil)
			pin.setWithEdge(1)
			expectState(t, states, TamperUnknown, time.Minute)
			expectState(t, states, TamperUnknown, 2*tamperRestartDelay)
			pin.fail(nil, nil)
			expectState(t, states, TamperClosed, 2*tamperRestartDelay)
		}
	})
	if count := bytes.Count(output.Bytes(), []byte("read failed")); count != 2 {
		t.Errorf("logged %d times: %s", count, &output)
	}
}

func TestTamperStopsWhileNobodyListens(t *testing.T) {
	watchTamper(t, func(*fakePin, <-chan TamperState) { synctest.Wait() })
}
