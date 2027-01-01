package mqtt

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Szbuli/smart-gateway/firmware/mqtt-gateway/internal/config"
	"github.com/eclipse/paho.golang/paho"
	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"
)

type errorCounter struct {
	atomic.Int64
}

func (c *errorCounter) record(string, error) {
	c.Add(1)
}

func ignoreError(string, error) {}

type testBroker struct {
	*mochi.Server
	settings config.Settings
	messages chan outgoingMessage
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

	host, port, err := net.SplitHostPort(listener.Address())
	if err != nil {
		t.Fatal(err)
	}
	b := &testBroker{
		Server: server,
		settings: config.Settings{Host: host, Port: port, Username: "user", Password: "secret",
			BaseTopic: "smarthome/rpi", GatewayName: "dev", TLSConfig: &tls.Config{RootCAs: trusted}},
		messages: make(chan outgoingMessage, 1000),
	}
	// Close can wait forever, because the broker loses track of a client that replaced another.
	t.Cleanup(func() { go server.Close() })
	err = server.Subscribe("#", 1, func(_ *mochi.Client, _ packets.Subscription, packet packets.Packet) {
		b.messages <- outgoingMessage{packet.TopicName, packet.Payload, packet.FixedHeader.Retain}
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *testBroker) waitFor(t *testing.T, topic, payload string) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case message := <-b.messages:
			if message.topic == topic && string(message.payload) == payload {
				return
			}
		case <-timeout:
			t.Fatalf("no %q on %s", payload, topic)
		}
	}
}

func (b *testBroker) dropConnections() {
	for _, client := range b.Clients.GetAll() {
		if !client.Net.Inline {
			client.Net.Conn.Close()
		}
	}
}

func TestGatewayConnection(t *testing.T) {
	b := startBroker(t, new(auth.AllowHook))
	if err := b.Publish("command/7", []byte("retained"), true, 0); err != nil {
		t.Fatal(err)
	}
	received := make(chan string, 10)
	client := NewClient(b.settings, ignoreError)
	client.Publish("event", []byte("before the connection"), false)
	client.Connect([]string{"command/+", "other"},
		func(topic string, payload []byte) { received <- topic + " " + string(payload) },
		func() { client.Publish("connected", nil, false) })
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-received:
			if got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("no %q", want)
		}
	}

	expect("command/7 retained")
	b.waitFor(t, "event", "before the connection")

	client.Publish("command/7", []byte("own"), false)
	b.waitFor(t, "command/7", "own")
	b.Publish("other", []byte("foreign"), false, 2)
	expect("other foreign")

	b.dropConnections()
	b.waitFor(t, "smarthome/rpi/dev/mqtt-gateway/status", Offline)
	client.Publish("event", []byte("during the outage"), false)
	b.waitFor(t, "event", "during the outage")
	expect("command/7 retained")
	b.Publish("command/8", []byte("after the outage"), false, 0)
	expect("command/8 after the outage")
}

func TestMessagesOfOtherGatewaysAreIgnored(t *testing.T) {
	b := startBroker(t, new(auth.AllowHook))
	otherSettings := b.settings
	otherSettings.GatewayName = "other"
	other := NewClient(otherSettings, ignoreError)
	other.Connect([]string{"unused"}, func(string, []byte) {}, func() {})
	other.Publish("config/7", []byte("stored"), true)
	b.waitFor(t, "config/7", "stored")

	received := make(chan string, 10)
	client := NewClient(b.settings, ignoreError)
	client.Connect([]string{"config/+", "count/+"},
		func(topic string, payload []byte) { received <- topic + " " + string(payload) }, func() {})
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-received:
			if got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("no %q", want)
		}
	}
	expect("config/7 stored")

	other.Publish("config/7", []byte("changed"), true)
	other.Publish("count/7", []byte("1"), false)
	b.waitFor(t, "count/7", "1")
	b.Publish("count/7", []byte("2"), false, 1)
	expect("count/7 2")
}

type restrictedHook struct {
	auth.AllowHook
	allowLogin bool
}

func (h *restrictedHook) OnConnectAuthenticate(*mochi.Client, packets.Packet) bool {
	return h.allowLogin
}

func (h *restrictedHook) OnACLCheck(_ *mochi.Client, _ string, write bool) bool {
	return write
}

func waitForError(t *testing.T, counter *errorCounter) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); counter.Load() == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no error was counted")
		}
	}
}

func TestBrokerErrorsAreCounted(t *testing.T) {
	for name, hook := range map[string]*restrictedHook{"login": {}, "subscribe": {allowLogin: true}} {
		t.Run(name, func(t *testing.T) {
			errorCount := &errorCounter{}
			client := NewClient(startBroker(t, hook).settings, errorCount.record)
			client.Connect([]string{"forbidden"}, func(string, []byte) {}, func() {})
			waitForError(t, errorCount)
		})
	}
}

type fakeBroker struct {
	results   []error
	published []string
}

func (b *fakeBroker) AwaitConnection(context.Context) error {
	if len(b.results) == 0 {
		return errors.New("shut down")
	}
	return nil
}

var errRejected = errors.New("rejected")

func (b *fakeBroker) Publish(_ context.Context, message *paho.Publish) (*paho.PublishResponse, error) {
	err := b.results[0]
	b.results = b.results[1:]
	b.published = append(b.published, message.Topic)
	if err == errRejected {
		return &paho.PublishResponse{ReasonCode: firstFailureReason}, err
	}
	return nil, err
}

func TestFailedMessagesAreRepeated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		errorCount := &errorCounter{}
		client := NewClient(config.Settings{}, errorCount.record)
		for _, topic := range []string{"a", "invalid", "forbidden", "b", "c"} {
			client.Publish(topic, nil, false)
		}
		fake := &fakeBroker{results: []error{errors.New("connection lost"), nil, paho.ErrInvalidArguments, errRejected, nil}}
		client.sendOutbox(fake)
		if want := []string{"a", "a", "invalid", "forbidden", "b"}; !slices.Equal(fake.published, want) {
			t.Errorf("got %v", fake.published)
		}
		if errorCount.Load() != 3 {
			t.Errorf("%d errors were counted", errorCount.Load())
		}
	})
}

func TestSubscriptionIsRepeated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var requests [][]string
		answers := []*paho.Suback{nil, {Reasons: []byte{2, 0x87, 2}}, {Reasons: []byte{2}}}
		send := func(_ context.Context, request *paho.Subscribe) (*paho.Suback, error) {
			var topics []string
			for _, subscription := range request.Subscriptions {
				topics = append(topics, subscription.Topic)
			}
			requests = append(requests, topics)
			answer := answers[len(requests)-1]
			if len(requests) < len(answers) {
				return answer, errRejected
			}
			return answer, nil
		}
		errorCount := &errorCounter{}
		subscribeUntilAccepted(t.Context(), send, []paho.SubscribeOptions{{Topic: "a"}, {Topic: "b"}, {Topic: "c"}}, errorCount.record)
		if want := [][]string{{"a", "b", "c"}, {"a", "b", "c"}, {"b"}}; !reflect.DeepEqual(requests, want) {
			t.Errorf("got %v", requests)
		}
		if errorCount.Load() != 2 {
			t.Errorf("%d errors were counted", errorCount.Load())
		}
	})
}

func TestSubscribingStopsWithTheConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(10*time.Millisecond, cancel)
		requests := 0
		subscribeUntilAccepted(ctx, func(context.Context, *paho.Subscribe) (*paho.Suback, error) {
			requests++
			return nil, errRejected
		}, nil, ignoreError)
		if requests != 1 {
			t.Errorf("%d requests", requests)
		}
	})
}

func TestReconnectingIsNeverImmediate(t *testing.T) {
	backoff := reconnectBackoff()
	for attempt := range 50 {
		if delay := backoff(attempt); delay < time.Second || delay > 2*time.Minute {
			t.Errorf("attempt %d waits %v", attempt, delay)
		}
	}
}
