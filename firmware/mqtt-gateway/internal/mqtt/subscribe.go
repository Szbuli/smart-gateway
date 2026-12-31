package mqtt

import (
	"context"
	"log"
	"time"

	"github.com/eclipse/paho.golang/paho"
)

const firstFailureReason = 0x80

type subscribeFunc func(context.Context, *paho.Subscribe) (*paho.Suback, error)

func subscribeUntilAccepted(ctx context.Context, subscribe subscribeFunc, subscriptions []paho.SubscribeOptions, onError ErrorHandler) {
	backoff := reconnectBackoff()
	for attempt := 0; ; attempt++ {
		suback, err := subscribe(ctx, &paho.Subscribe{Subscriptions: subscriptions})
		if err == nil || ctx.Err() != nil {
			return
		}
		onError("subscribe", err)
		if suback != nil && len(suback.Reasons) == len(subscriptions) {
			subscriptions = rejectedSubscriptions(subscriptions, suback.Reasons)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff(attempt)):
		}
	}
}

func rejectedSubscriptions(subscriptions []paho.SubscribeOptions, reasons []byte) []paho.SubscribeOptions {
	var rejected []paho.SubscribeOptions
	for i, reason := range reasons {
		if reason >= firstFailureReason {
			log.Printf("mqtt subscribe %s: reason code 0x%X", subscriptions[i].Topic, reason)
			rejected = append(rejected, subscriptions[i])
		}
	}
	return rejected
}
