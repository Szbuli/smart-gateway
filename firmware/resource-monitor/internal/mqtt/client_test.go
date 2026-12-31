package mqtt

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"math/big"
	"net"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Szbuli/smart-gateway/firmware/resource-monitor/internal/config"
	"github.com/eclipse/paho.golang/paho"
	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"
)

const statusTopic = "smarthome/rpi/dev/resource-monitor/status"

type testBroker struct {
	*mochi.Server
	settings config.Settings
	messages chan string
}

func startBroker(t *testing.T, hook mochi.Hook) *testBroker {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	trusted := x509.NewCertPool()
	trusted.AddCert(certificate)

	server := mochi.New(&mochi.Options{InlineClient: true, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	server.AddHook(hook, nil)
	listener := listeners.NewTCP(listeners.Config{
		ID:        "tls",
		Address:   "127.0.0.1:0",
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}},
	})
	if err := server.AddListener(listener); err != nil {
		t.Fatal(err)
	}
	if err := server.Serve(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { go server.Close() })

	host, port, err := net.SplitHostPort(listener.Address())
	if err != nil {
		t.Fatal(err)
	}
	b := &testBroker{
		Server: server,
		settings: config.Settings{Host: host, Port: port, Username: "user", Password: "secret",
			BaseTopic: "smarthome/rpi/", DeviceName: "dev", TLSConfig: &tls.Config{RootCAs: trusted}},
		messages: make(chan string, 100),
	}
	err = server.Subscribe("#", 1, func(_ *mochi.Client, _ packets.Subscription, packet packets.Packet) {
		b.messages <- packet.TopicName + " " + string(packet.Payload)
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *testBroker) waitFor(t *testing.T, message string) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case got := <-b.messages:
			if got == message {
				return
			}
		case <-timeout:
			t.Fatalf("no %q", message)
		}
	}
}

func (b *testBroker) retained(topic string) []string {
	var payloads []string
	for _, packet := range b.Topics.Messages(topic) {
		payloads = append(payloads, string(packet.Payload))
	}
	return payloads
}

func waitForAddress(t *testing.T, addresses <-chan string) {
	t.Helper()
	select {
	case address := <-addresses:
		if address != "127.0.0.1" {
			t.Errorf("local address is %q", address)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("not connected")
	}
}

func TestConnection(t *testing.T) {
	t.Parallel()
	b := startBroker(t, new(auth.AllowHook))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addresses := make(chan string, 10)
	client := Connect(ctx, b.settings, func(address string) { addresses <- address })

	waitForAddress(t, addresses)
	b.waitFor(t, statusTopic+" online")
	client.Publish("event", []byte("1"), false)
	b.waitFor(t, "event 1")
	client.Publish("state", []byte("2"), true)
	b.waitFor(t, "state 2")
	if got := b.retained("state"); !slices.Equal(got, []string{"2"}) {
		t.Errorf("retained %v", got)
	}
	if got := b.retained("event"); got != nil {
		t.Errorf("retained %v", got)
	}

	for _, connection := range b.Clients.GetAll() {
		if !connection.Net.Inline {
			connection.Net.Conn.Close()
		}
	}
	b.waitFor(t, statusTopic+" offline")
	waitForAddress(t, addresses)
	b.waitFor(t, statusTopic+" online")
	client.Publish("event", []byte("after the outage"), false)
	b.waitFor(t, "event after the outage")

	cancel()
	client.WaitUntilClosed()
	b.waitFor(t, statusTopic+" offline")
	if got := b.retained(statusTopic); !slices.Equal(got, []string{Offline}) {
		t.Errorf("status is %v", got)
	}
}

func TestPublishWithoutConnectionDoesNotBlock(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	settings := config.Settings{Host: "127.0.0.1", Port: "1", BaseTopic: "base/", DeviceName: "dev"}
	client := Connect(ctx, settings, func(string) { t.Error("connected") })
	done := make(chan struct{})
	go func() {
		client.Publish("event", nil, false)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("publish waits for the connection")
	}
}

type rejectingHook struct{ auth.AllowHook }

func (rejectingHook) OnACLCheck(*mochi.Client, string, bool) bool { return false }

func TestRejectedMessagesDoNotStopTheClient(t *testing.T) {
	t.Parallel()
	b := startBroker(t, new(rejectingHook))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addresses := make(chan string, 10)
	client := Connect(ctx, b.settings, func(address string) { addresses <- address })
	waitForAddress(t, addresses)
	client.Publish("invalid/#", nil, false)
	client.Publish("event", []byte(strings.Repeat("x", 1000)), false)
}

func TestSilentServerDoesNotBlockForever(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	got := options(config.Settings{Host: host, Port: port}, nil)
	result := make(chan error, 1)
	go func() {
		_, err := got.AttemptConnection(context.Background(), got, got.ServerUrls[0])
		result <- err
	}()
	select {
	case err := <-result:
		if err == nil {
			t.Error("connected to a silent server")
		}
	case <-time.After(dialTimeout + 5*time.Second):
		t.Error("the connection attempt does not end")
	}
}

func TestBlockedConnectionFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		connection, server := net.Pipe()
		defer server.Close()
		if _, err := (limitedConnection{connection}).Write([]byte("message")); err == nil {
			t.Error("wrote to a blocked connection")
		}
		connection.Close()
		if _, err := (limitedConnection{connection}).Write([]byte("message")); err == nil {
			t.Error("wrote to a closed connection")
		}
	})
}

func TestOptions(t *testing.T) {
	settings := config.Settings{Host: "broker", Port: "8883", Username: "me", Password: "secret", BaseTopic: "base/", DeviceName: "dev"}
	got := options(settings, nil)
	if got.ServerUrls[0].String() != "tls://broker:8883" || got.ClientID != "resource-monitor-dev" {
		t.Errorf("connects to %s as %s", got.ServerUrls[0], got.ClientID)
	}
	if got.ConnectUsername != "me" || string(got.ConnectPassword) != "secret" {
		t.Error("the credentials are not used")
	}
	got.OnServerDisconnect(&paho.Disconnect{ReasonCode: 0x8E})
	for attempt, limits := range map[int][2]time.Duration{0: {time.Second, 4 * time.Second}, 20: {time.Second, time.Minute}} {
		if delay := got.ReconnectBackoff(attempt); delay < limits[0] || delay > limits[1] {
			t.Errorf("attempt %d waits %s", attempt, delay)
		}
	}
}
