package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
)

const (
	atMostOnce  = 0
	atLeastOnce = 1
	exactlyOnce = 2

	keepAliveSeconds   = 60
	receiveMaximum     = 100
	publishRetryDelay  = time.Second
	disconnectWithWill = 0x04
	firstFailureReason = 0x80
	clientIDPrefix     = "mqtt-gateway-"
)

type Broker interface {
	AwaitConnection(context.Context) error
	Publish(context.Context, *paho.Publish) (*paho.PublishResponse, error)
}

type MQTTClient struct {
	settings Settings
	stats    *Stats
	outbox   *Outbox
}

func newMQTTClient(settings Settings, stats *Stats) *MQTTClient {
	return &MQTTClient{settings: settings, stats: stats, outbox: newOutbox()}
}

func (c *MQTTClient) connect(topics []string, handle func(topic string, payload []byte), onConnect func()) {
	var subscriptions []paho.SubscribeOptions
	for _, topic := range topics {
		subscriptions = append(subscriptions, paho.SubscribeOptions{Topic: topic, QoS: exactlyOnce, NoLocal: true})
	}

	var stopSubscribing context.CancelFunc
	config := brokerConfig(c.settings, c.stats, Session{
		clientID:    clientIDPrefix + c.settings.gatewayName,
		statusTopic: c.settings.topic("status"),
		onUp: func(manager *autopaho.ConnectionManager) {
			log.Print("connected to mqtt")
			c.outbox.setConnected(true)
			onConnect()
			ctx, cancel := context.WithCancel(context.Background())
			stopSubscribing = cancel
			go subscribeUntilAccepted(ctx, manager.Subscribe, subscriptions, c.stats)
		},
		onDown: func() {
			stopSubscribing()
			c.outbox.setConnected(false)
			log.Print("disconnected from mqtt")
		},
	})
	config.OnPublishReceived = []func(paho.PublishReceived) (bool, error){
		func(received paho.PublishReceived) (bool, error) {
			handle(received.Packet.Topic, received.Packet.Payload)
			return true, nil
		},
	}

	go c.sendOutbox(connectBroker(config))
}

func (c *MQTTClient) publish(topic string, payload []byte, retain bool) {
	c.outbox.add(MQTTMessage{topic, payload, retain})
}

func (c *MQTTClient) sendOutbox(broker Broker) {
	for broker.AwaitConnection(context.Background()) == nil {
		message := c.outbox.next()
		response, err := publishTo(broker, message, atLeastOnce)
		if err == nil {
			continue
		}
		c.stats.recordMQTTError("publish "+message.topic, err)
		rejected := response != nil || errors.Is(err, paho.ErrInvalidArguments)
		if !rejected {
			c.outbox.putBack(message)
			time.Sleep(publishRetryDelay)
		}
	}
}

func publishTo(broker Broker, message MQTTMessage, qos byte) (*paho.PublishResponse, error) {
	return broker.Publish(context.Background(), &paho.Publish{
		Topic:   message.topic,
		Payload: message.payload,
		Retain:  message.retain,
		QoS:     qos,
	})
}

type subscribeFunc func(context.Context, *paho.Subscribe) (*paho.Suback, error)

func subscribeUntilAccepted(ctx context.Context, subscribe subscribeFunc, subscriptions []paho.SubscribeOptions, stats *Stats) {
	backoff := reconnectBackoff()
	for attempt := 0; ; attempt++ {
		suback, err := subscribe(ctx, &paho.Subscribe{Subscriptions: subscriptions})
		if err == nil || ctx.Err() != nil {
			return
		}
		stats.recordMQTTError("subscribe", err)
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

type Session struct {
	clientID, statusTopic string
	onUp                  func(*autopaho.ConnectionManager)
	onDown                func()
}

func brokerConfig(settings Settings, stats *Stats, session Session) autopaho.ClientConfig {
	address := &url.URL{Scheme: "tls", Host: net.JoinHostPort(settings.host, settings.port)}
	recordError := func(err error) {
		stats.recordMQTTError("connection of "+session.statusTopic, err)
	}
	return autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{address},
		TlsCfg:                        settings.tlsConfig,
		KeepAlive:                     keepAliveSeconds,
		CleanStartOnInitialConnection: true,
		ReconnectBackoff:              reconnectBackoff(),
		ConnectUsername:               settings.username,
		ConnectPassword:               []byte(settings.password),
		WillMessage:                   &paho.WillMessage{Topic: session.statusTopic, Payload: []byte(offline), Retain: true},
		ConnectPacketBuilder: func(connect *paho.Connect, _ *url.URL) (*paho.Connect, error) {
			maximum := uint16(receiveMaximum)
			connect.Properties = &paho.ConnectProperties{ReceiveMaximum: &maximum}
			return connect, nil
		},
		DisconnectPacketBuilder: func() *paho.Disconnect {
			return &paho.Disconnect{ReasonCode: disconnectWithWill}
		},
		OnConnectionUp: func(manager *autopaho.ConnectionManager, _ *paho.Connack) {
			if _, err := publishTo(manager, MQTTMessage{session.statusTopic, []byte(online), true}, atMostOnce); err != nil {
				recordError(err)
			}
			session.onUp(manager)
		},
		OnConnectionDown: func() bool {
			session.onDown()
			return true
		},
		OnConnectError: recordError,
		ClientConfig: paho.ClientConfig{
			ClientID:      session.clientID,
			OnClientError: recordError,
			OnServerDisconnect: func(disconnect *paho.Disconnect) {
				recordError(fmt.Errorf("closed by the broker, reason code 0x%X", disconnect.ReasonCode))
			},
		},
	}
}

func connectBroker(config autopaho.ClientConfig) *autopaho.ConnectionManager {
	manager, err := autopaho.NewConnection(context.Background(), config)
	if err != nil {
		panic(err)
	}
	return manager
}

func reconnectBackoff() func(attempt int) time.Duration {
	backoff := autopaho.NewExponentialBackoff(time.Second, 2*time.Minute, 2*time.Second, 2)
	return func(attempt int) time.Duration {
		return backoff(attempt + 1)
	}
}
