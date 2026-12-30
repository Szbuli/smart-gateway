package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
)

const (
	keepAliveSeconds   = 60
	receiveMaximum     = 100
	publishRetryDelay  = time.Second
	disconnectTimeout  = 5 * time.Second
	disconnectWithWill = 0x04
	rejected           = 0x80
	clientIDPrefix     = "mqtt-gateway-"
)

type broker interface {
	AwaitConnection(context.Context) error
	Publish(context.Context, *paho.Publish) (*paho.PublishResponse, error)
}

type mqttClient struct {
	settings Settings
	stats    *Stats
	outbox   *outbox
}

func newMQTTClient(settings Settings, stats *Stats) *mqttClient {
	return &mqttClient{settings: settings, stats: stats, outbox: newOutbox()}
}

func (c *mqttClient) connect(topics []string, handle func(topic string, payload []byte), onConnect func()) {
	var subscriptions []paho.SubscribeOptions
	for _, topic := range topics {
		subscriptions = append(subscriptions, paho.SubscribeOptions{Topic: topic, QoS: 2, NoLocal: true})
	}

	config := brokerConfig(c.settings, c.stats, c.settings.topic("status"))
	config.ClientID = clientIDPrefix + c.settings.GatewayName
	publishOnline := config.OnConnectionUp
	var stopSubscribing context.CancelFunc
	config.OnConnectionUp = func(manager *autopaho.ConnectionManager, connack *paho.Connack) {
		log.Print("connected to mqtt")
		publishOnline(manager, connack)
		c.outbox.setConnected(true)
		onConnect()
		var ctx context.Context
		ctx, stopSubscribing = context.WithCancel(context.Background())
		go subscribe(ctx, manager.Subscribe, subscriptions, c.stats)
	}
	config.OnConnectionDown = func() bool {
		stopSubscribing()
		c.outbox.setConnected(false)
		log.Print("disconnected from mqtt")
		return true
	}
	config.OnPublishReceived = []func(paho.PublishReceived) (bool, error){
		func(received paho.PublishReceived) (bool, error) {
			handle(received.Packet.Topic, received.Packet.Payload)
			return true, nil
		},
	}

	go c.sendOutbox(connectBroker(config))
}

func (c *mqttClient) Publish(topic string, payload []byte, retain bool) {
	c.outbox.add(outgoing{topic, payload, retain})
}

func (c *mqttClient) sendOutbox(broker broker) {
	for broker.AwaitConnection(context.Background()) == nil {
		message := c.outbox.next()
		response, err := publish(broker, message, 1)
		if err == nil {
			continue
		}
		mqttFailed(c.stats, "publish "+message.topic, err)
		if response == nil && !errors.Is(err, paho.ErrInvalidArguments) {
			c.outbox.putBack(message)
			time.Sleep(publishRetryDelay)
		}
	}
}

type subscribeFunc func(context.Context, *paho.Subscribe) (*paho.Suback, error)

func subscribe(ctx context.Context, send subscribeFunc, subscriptions []paho.SubscribeOptions, stats *Stats) {
	backoff := reconnectBackoff()
	for attempt := 0; ; attempt++ {
		suback, err := send(ctx, &paho.Subscribe{Subscriptions: subscriptions})
		if err == nil || ctx.Err() != nil {
			return
		}
		mqttFailed(stats, "subscribe", err)
		if suback != nil && len(suback.Reasons) == len(subscriptions) {
			var failed []paho.SubscribeOptions
			for i, reason := range suback.Reasons {
				if reason >= rejected {
					log.Printf("mqtt subscribe %s: reason code 0x%X", subscriptions[i].Topic, reason)
					failed = append(failed, subscriptions[i])
				}
			}
			subscriptions = failed
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff(attempt)):
		}
	}
}

func mqttFailed(stats *Stats, action string, err error) {
	log.Printf("mqtt %s: %v", action, err)
	stats.mqttErrors.Add(1)
}

type deviceConnection struct {
	manager *autopaho.ConnectionManager
	up      atomic.Bool
}

func connectDevice(settings Settings, stats *Stats, statusTopic string) connection {
	device := &deviceConnection{}
	config := brokerConfig(settings, stats, statusTopic)
	publishOnline := config.OnConnectionUp
	config.OnConnectionUp = func(manager *autopaho.ConnectionManager, connack *paho.Connack) {
		publishOnline(manager, connack)
		device.up.Store(true)
	}
	config.OnConnectionDown = func() bool {
		device.up.Store(false)
		return true
	}
	device.manager = connectBroker(config)
	return device
}

func (c *deviceConnection) connected() bool {
	return c.up.Load()
}

func (c *deviceConnection) disconnect() {
	ctx, cancel := context.WithTimeout(context.Background(), disconnectTimeout)
	defer cancel()
	if err := c.manager.Disconnect(ctx); err != nil {
		log.Printf("mqtt disconnect: %v", err)
	}
}

func connectBroker(config autopaho.ClientConfig) *autopaho.ConnectionManager {
	manager, err := autopaho.NewConnection(context.Background(), config)
	if err != nil {
		panic(err)
	}
	return manager
}

func brokerConfig(settings Settings, stats *Stats, statusTopic string) autopaho.ClientConfig {
	address := &url.URL{Scheme: "tls", Host: net.JoinHostPort(settings.Host, settings.Port)}
	failed := func(err error) {
		mqttFailed(stats, "connection of "+statusTopic, err)
	}
	return autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{address},
		TlsCfg:                        settings.tlsConfig,
		KeepAlive:                     keepAliveSeconds,
		CleanStartOnInitialConnection: true,
		ReconnectBackoff:              reconnectBackoff(),
		ConnectUsername:               settings.Username,
		ConnectPassword:               []byte(settings.Password),
		WillMessage:                   &paho.WillMessage{Topic: statusTopic, Payload: []byte(offline), Retain: true},
		ConnectPacketBuilder: func(connect *paho.Connect, _ *url.URL) (*paho.Connect, error) {
			maximum := uint16(receiveMaximum)
			connect.Properties = &paho.ConnectProperties{ReceiveMaximum: &maximum}
			return connect, nil
		},
		DisconnectPacketBuilder: func() *paho.Disconnect {
			return &paho.Disconnect{ReasonCode: disconnectWithWill}
		},
		OnConnectionUp: func(manager *autopaho.ConnectionManager, _ *paho.Connack) {
			if _, err := publish(manager, outgoing{statusTopic, []byte(online), true}, 0); err != nil {
				failed(err)
			}
		},
		OnConnectError: failed,
		ClientConfig: paho.ClientConfig{
			ClientID:      clientIDPrefix + settings.GatewayName + "-" + strings.ReplaceAll(statusTopic, "/", "-"),
			OnClientError: failed,
			OnServerDisconnect: func(disconnect *paho.Disconnect) {
				failed(fmt.Errorf("closed by the broker, reason code 0x%X", disconnect.ReasonCode))
			},
		},
	}
}

func reconnectBackoff() func(int) time.Duration {
	backoff := autopaho.NewExponentialBackoff(time.Second, 2*time.Minute, 2*time.Second, 2)
	return func(attempt int) time.Duration {
		return backoff(attempt + 1)
	}
}

func publish(broker broker, message outgoing, qos byte) (*paho.PublishResponse, error) {
	return broker.Publish(context.Background(), &paho.Publish{
		Topic:   message.topic,
		Payload: message.payload,
		Retain:  message.retain,
		QoS:     qos,
	})
}
