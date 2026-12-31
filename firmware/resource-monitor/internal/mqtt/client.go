package mqtt

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"time"

	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/config"
	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/packets"
	"github.com/eclipse/paho.golang/paho"
)

const (
	Online  = "online"
	Offline = "offline"

	keepAliveSeconds = 20
	receiveMaximum   = 10
	dialTimeout      = 10 * time.Second
	writeTimeout     = 10 * time.Second
	closeTimeout     = 2 * time.Second

	disconnectWithWill = 0x04
)

type Client struct {
	manager *autopaho.ConnectionManager
}

func Connect(ctx context.Context, settings config.Settings, onConnect func(localAddress string)) *Client {
	manager, err := autopaho.NewConnection(ctx, options(settings, onConnect))
	if err != nil {
		panic(err)
	}
	return &Client{manager}
}

func (c *Client) WaitUntilClosed() {
	select {
	case <-c.manager.Done():
	case <-time.After(closeTimeout):
	}
}

func (c *Client) Publish(topic string, payload []byte, retain bool) {
	if err := publish(c.manager, topic, payload, retain); err != nil && !errors.Is(err, autopaho.ConnectionDownError) {
		log.Printf("publish %s: %v", topic, err)
	}
}

func publish(manager *autopaho.ConnectionManager, topic string, payload []byte, retain bool) error {
	_, err := manager.Publish(context.Background(), &paho.Publish{Topic: topic, Payload: payload, Retain: retain})
	return err
}

func options(settings config.Settings, onConnect func(localAddress string)) autopaho.ClientConfig {
	broker := net.JoinHostPort(settings.Host, settings.Port)
	statusTopic := settings.Topic("status")
	localAddress := ""
	return autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{{Scheme: "tls", Host: broker}},
		KeepAlive:                     keepAliveSeconds,
		CleanStartOnInitialConnection: true,
		ReconnectBackoff:              reconnectBackoff(),
		ConnectUsername:               settings.Username,
		ConnectPassword:               []byte(settings.Password),
		WillMessage:                   &paho.WillMessage{Topic: statusTopic, Payload: []byte(Offline), Retain: true},
		ConnectPacketBuilder: func(connect *paho.Connect, _ *url.URL) (*paho.Connect, error) {
			maximum := uint16(receiveMaximum)
			connect.Properties = &paho.ConnectProperties{ReceiveMaximum: &maximum}
			return connect, nil
		},
		DisconnectPacketBuilder: func() *paho.Disconnect {
			return &paho.Disconnect{ReasonCode: disconnectWithWill}
		},
		AttemptConnection: func(ctx context.Context, _ autopaho.ClientConfig, _ *url.URL) (net.Conn, error) {
			dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: dialTimeout}, Config: settings.TLSConfig}
			connection, err := dialer.DialContext(ctx, "tcp", broker)
			if err != nil {
				return nil, err
			}
			localAddress = connection.LocalAddr().(*net.TCPAddr).IP.String()
			return packets.NewThreadSafeConn(limitedConnection{connection}), nil
		},
		OnConnectionUp: func(manager *autopaho.ConnectionManager, _ *paho.Connack) {
			log.Print("connected to mqtt")
			if err := publish(manager, statusTopic, []byte(Online), true); err != nil {
				log.Printf("publish %s: %v", statusTopic, err)
			}
			onConnect(localAddress)
		},
		OnConnectionDown: func() bool {
			log.Print("disconnected from mqtt")
			return true
		},
		OnConnectError: logError,
		ClientConfig: paho.ClientConfig{
			ClientID:      "resource-monitor-" + settings.DeviceName,
			OnClientError: logError,
			OnServerDisconnect: func(disconnect *paho.Disconnect) {
				logError(fmt.Errorf("closed by the broker, reason code 0x%X", disconnect.ReasonCode))
			},
		},
	}
}

type limitedConnection struct{ net.Conn }

func (c limitedConnection) Write(data []byte) (int, error) {
	if err := c.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return 0, err
	}
	return c.Conn.Write(data)
}

func logError(err error) {
	log.Printf("mqtt: %v", err)
}

func reconnectBackoff() func(attempt int) time.Duration {
	backoff := autopaho.NewExponentialBackoff(time.Second, time.Minute, 2*time.Second, 2)
	return func(attempt int) time.Duration {
		return backoff(attempt + 1)
	}
}
