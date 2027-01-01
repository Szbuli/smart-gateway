package mqtt

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/config"
	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
)

const (
	Online  = "online"
	Offline = "offline"

	atMostOnce  = 0
	atLeastOnce = 1
	exactlyOnce = 2

	publishRetryDelay = time.Second
	clientIDPrefix    = "mqtt-gateway-"

	senderProperty = "sender"
	gatewaySender  = "mqtt-gateway"
)

type ErrorHandler func(action string, err error)

type publisher interface {
	AwaitConnection(context.Context) error
	Publish(context.Context, *paho.Publish) (*paho.PublishResponse, error)
}

type Client struct {
	settings config.Settings
	onError  ErrorHandler
	outbox   *outbox
}

func NewClient(settings config.Settings, onError ErrorHandler) *Client {
	return &Client{settings: settings, onError: onError, outbox: newOutbox()}
}

func (c *Client) Connect(topics []string, handle func(topic string, payload []byte), onConnect func()) {
	var subscriptions []paho.SubscribeOptions
	for _, topic := range topics {
		subscriptions = append(subscriptions, paho.SubscribeOptions{Topic: topic, QoS: exactlyOnce, NoLocal: true})
	}

	var stopSubscribing context.CancelFunc
	options := brokerConfig(c.settings, c.onError, brokerSession{
		clientID:    clientIDPrefix + c.settings.GatewayName,
		statusTopic: c.settings.Topic("status"),
		onUp: func(manager *autopaho.ConnectionManager) {
			log.Print("connected to mqtt")
			c.outbox.setConnected(true)
			onConnect()
			ctx, cancel := context.WithCancel(context.Background())
			stopSubscribing = cancel
			go subscribeUntilAccepted(ctx, manager.Subscribe, subscriptions, c.onError)
		},
		onDown: func() {
			stopSubscribing()
			c.outbox.setConnected(false)
			log.Print("disconnected from mqtt")
		},
	})
	options.OnPublishReceived = []func(paho.PublishReceived) (bool, error){
		func(received paho.PublishReceived) (bool, error) {
			if !isFromAnotherGateway(received.Packet) {
				handle(received.Packet.Topic, received.Packet.Payload)
			}
			return true, nil
		},
	}

	go c.sendOutbox(connectBroker(options))
}

func isFromAnotherGateway(message *paho.Publish) bool {
	// stored settings are for the devices, whoever sent them
	return !message.Retain && message.Properties.User.Get(senderProperty) == gatewaySender
}

func (c *Client) Publish(topic string, payload []byte, retain bool) {
	c.outbox.add(outgoingMessage{topic, payload, retain})
}

func (c *Client) sendOutbox(broker publisher) {
	for broker.AwaitConnection(context.Background()) == nil {
		message := c.outbox.next()
		response, err := publishTo(broker, message, atLeastOnce)
		if err == nil {
			continue
		}
		c.onError("publish "+message.topic, err)
		rejected := response != nil || errors.Is(err, paho.ErrInvalidArguments)
		if !rejected {
			c.outbox.putBack(message)
			time.Sleep(publishRetryDelay)
		}
	}
}

func publishTo(broker publisher, message outgoingMessage, qos byte) (*paho.PublishResponse, error) {
	return broker.Publish(context.Background(), &paho.Publish{
		Topic:   message.topic,
		Payload: message.payload,
		Retain:  message.retain,
		QoS:     qos,
		Properties: &paho.PublishProperties{
			User: paho.UserProperties{{Key: senderProperty, Value: gatewaySender}},
		},
	})
}
