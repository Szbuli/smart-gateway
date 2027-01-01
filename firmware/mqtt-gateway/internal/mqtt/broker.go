package mqtt

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"time"

	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/config"
	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
)

const (
	keepAliveSeconds   = 60
	receiveMaximum     = 100
	disconnectWithWill = 0x04
)

type brokerSession struct {
	clientID, statusTopic string
	onUp                  func(*autopaho.ConnectionManager)
	onDown                func()
}

func brokerConfig(settings config.Settings, onError ErrorHandler, session brokerSession) autopaho.ClientConfig {
	address := &url.URL{Scheme: "tls", Host: net.JoinHostPort(settings.Host, settings.Port)}
	recordError := func(err error) {
		onError("connection of "+session.statusTopic, err)
	}
	return autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{address},
		TlsCfg:                        settings.TLSConfig,
		KeepAlive:                     keepAliveSeconds,
		CleanStartOnInitialConnection: true,
		ReconnectBackoff:              reconnectBackoff(),
		ConnectUsername:               settings.Username,
		ConnectPassword:               []byte(settings.Password),
		WillMessage:                   &paho.WillMessage{Topic: session.statusTopic, Payload: []byte(Offline), Retain: true},
		ConnectPacketBuilder: func(connect *paho.Connect, _ *url.URL) (*paho.Connect, error) {
			maximum := uint16(receiveMaximum)
			connect.Properties = &paho.ConnectProperties{ReceiveMaximum: &maximum, RequestProblemInfo: true}
			return connect, nil
		},
		DisconnectPacketBuilder: func() *paho.Disconnect {
			return &paho.Disconnect{ReasonCode: disconnectWithWill}
		},
		OnConnectionUp: func(manager *autopaho.ConnectionManager, _ *paho.Connack) {
			if _, err := publishTo(manager, outgoingMessage{session.statusTopic, []byte(Online), true}, atMostOnce); err != nil {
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

func connectBroker(options autopaho.ClientConfig) *autopaho.ConnectionManager {
	manager, err := autopaho.NewConnection(context.Background(), options)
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
