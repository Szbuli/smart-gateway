package sensor

import (
	"context"
	"log"
	"time"
)

const (
	tamperPin          = 17
	tamperChecks       = 5
	tamperCheckDelay   = 300 * time.Millisecond
	tamperRestartDelay = time.Minute
)

const TamperName = "tamper"

type TamperState string

const (
	TamperOpened  TamperState = "ON"
	TamperClosed  TamperState = "OFF"
	TamperUnknown TamperState = ""
)

type inputPin interface {
	Value() (int, error)
	Close() error
}

type Tamper struct {
	openPin func(onEdge func()) (inputPin, error)
}

func NewTamper() *Tamper {
	return &Tamper{openPin: openTamperPin}
}

func (t *Tamper) Watch(ctx context.Context, states chan<- TamperState) {
	lastError := ""
	report := func(state TamperState) {
		if state != TamperUnknown {
			lastError = ""
		}
		send(ctx, states, state)
	}
	for ctx.Err() == nil {
		if err := t.watch(ctx, report); err != nil {
			if err.Error() != lastError {
				log.Printf("tamper: %v", err)
				lastError = err.Error()
			}
			report(TamperUnknown)
		}
		wait(ctx, time.After(tamperRestartDelay))
	}
}

func (t *Tamper) watch(ctx context.Context, report func(TamperState)) error {
	edges := make(chan time.Time, 1)
	pin, err := t.openPin(func() {
		select {
		case edges <- time.Now():
		default:
		}
	})
	if err != nil {
		return err
	}
	defer pin.Close()

	reported := TamperUnknown
	for ctx.Err() == nil {
		for range tamperChecks {
			value, err := pin.Value()
			if err != nil {
				return err
			}
			state := TamperClosed
			if value == 0 {
				state = TamperOpened
			}
			if state != reported {
				report(state)
				reported = state
			}
			wait(ctx, time.After(tamperCheckDelay))
		}
		wait(ctx, edges)
	}
	return nil
}

func send(ctx context.Context, states chan<- TamperState, state TamperState) {
	select {
	case states <- state:
	case <-ctx.Done():
	}
}

func wait(ctx context.Context, event <-chan time.Time) {
	select {
	case <-event:
	case <-ctx.Done():
	}
}
