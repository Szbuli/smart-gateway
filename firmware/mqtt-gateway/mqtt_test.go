package main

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
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eclipse/paho.golang/paho"
	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"
)

func write(t *testing.T, file, content string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

type testBroker struct {
	*mochi.Server
	settings Settings
	messages chan outgoing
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
	t.Cleanup(func() { server.Close() })

	host, port, err := net.SplitHostPort(listener.Address())
	if err != nil {
		t.Fatal(err)
	}
	b := &testBroker{
		Server: server,
		settings: Settings{Host: host, Port: port, Username: "user", Password: "secret",
			BaseTopic: "smarthome/rpi", GatewayName: "dev", tlsConfig: &tls.Config{RootCAs: trusted}},
		messages: make(chan outgoing, 1000),
	}
	err = server.Subscribe("#", 1, func(_ *mochi.Client, _ packets.Subscription, packet packets.Packet) {
		b.messages <- outgoing{packet.TopicName, packet.Payload, packet.FixedHeader.Retain}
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
			client.Stop(io.EOF)
		}
	}
}

func TestDeviceConnectionReportsAvailability(t *testing.T) {
	b := startBroker(t, new(auth.AllowHook))
	device := connectDevice(b.settings, &Stats{}, "device/status")
	b.waitFor(t, "device/status", online)
	for !device.connected() {
		time.Sleep(time.Millisecond)
	}
	b.dropConnections()
	b.waitFor(t, "device/status", offline)
	b.waitFor(t, "device/status", online)
	device.disconnect()
	b.waitFor(t, "device/status", offline)
}

func TestGatewayConnection(t *testing.T) {
	b := startBroker(t, new(auth.AllowHook))
	if err := b.Publish("command/7", []byte("retained"), true, 0); err != nil {
		t.Fatal(err)
	}
	received := make(chan string, 10)
	client := newMQTTClient(b.settings, &Stats{})
	client.Publish("event", []byte("before the connection"), false)
	client.connect([]string{"command/+", "other"},
		func(topic string, payload []byte) { received <- topic + " " + string(payload) },
		func() { publishGatewayDiscovery(client, b.settings, "1.2.3") })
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
	b.waitFor(t, "smarthome/rpi/dev/mqtt-gateway/status", offline)
	client.Publish("event", []byte("during the outage"), false)
	b.waitFor(t, "event", "during the outage")
	expect("command/7 retained")
	b.Publish("command/8", []byte("after the outage"), false, 0)
	expect("command/8 after the outage")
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

func waitForError(t *testing.T, counter *atomic.Int64) {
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
			stats := &Stats{}
			client := newMQTTClient(startBroker(t, hook).settings, stats)
			client.connect([]string{"forbidden"}, func(string, []byte) {}, func() {})
			waitForError(t, &stats.mqttErrors)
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
		return &paho.PublishResponse{ReasonCode: rejected}, err
	}
	return nil, err
}

func TestFailedMessagesAreRepeated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stats := &Stats{}
		client := newMQTTClient(Settings{}, stats)
		for _, topic := range []string{"a", "invalid", "forbidden", "b", "c"} {
			client.Publish(topic, nil, false)
		}
		fake := &fakeBroker{results: []error{errors.New("connection lost"), nil, paho.ErrInvalidArguments, errRejected, nil}}
		client.sendOutbox(fake)
		if want := []string{"a", "a", "invalid", "forbidden", "b"}; !slices.Equal(fake.published, want) {
			t.Errorf("got %v", fake.published)
		}
		if stats.mqttErrors.Load() != 3 {
			t.Errorf("%d errors were counted", stats.mqttErrors.Load())
		}
	})
}

func TestOutboxKeepsTheLatestStateDuringAnOutage(t *testing.T) {
	box := newOutbox()
	message := func(topic, payload string) outgoing { return outgoing{topic, []byte(payload), false} }
	expect := func(want ...string) {
		t.Helper()
		var got []string
		for len(box.messages) > 0 {
			next := box.next()
			got = append(got, next.topic+" "+string(next.payload))
		}
		if !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	}

	box.add(message("door", "ON"))
	for i := range 2000 {
		box.add(message("counter", strconv.Itoa(i)))
	}
	expect("door ON", "counter 1999")

	box.setConnected(true)
	box.add(message("door", "ON"))
	box.add(message("door", "OFF"))
	expect("door ON", "door OFF")

	box.add(message("counter", "2"))
	box.putBack(message("counter", "1"))
	box.putBack(message("door", "ON"))
	expect("door ON", "counter 2")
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
		stats := &Stats{}
		subscribe(t.Context(), send, []paho.SubscribeOptions{{Topic: "a"}, {Topic: "b"}, {Topic: "c"}}, stats)
		if want := [][]string{{"a", "b", "c"}, {"a", "b", "c"}, {"b"}}; !reflect.DeepEqual(requests, want) {
			t.Errorf("got %v", requests)
		}
		if stats.mqttErrors.Load() != 2 {
			t.Errorf("%d errors were counted", stats.mqttErrors.Load())
		}
	})
}

func TestSubscribingStopsWithTheConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(10*time.Millisecond, cancel)
		requests := 0
		subscribe(ctx, func(context.Context, *paho.Subscribe) (*paho.Suback, error) {
			requests++
			return nil, errRejected
		}, nil, &Stats{})
		if requests != 1 {
			t.Errorf("%d requests", requests)
		}
	})
}

func TestRestartedGatewayReplacesItsOldConnection(t *testing.T) {
	b := startBroker(t, new(auth.AllowHook))
	connectDevice(b.settings, &Stats{}, "device/status")
	b.waitFor(t, "device/status", online)
	stats := &Stats{}
	first := brokerConfig(b.settings, stats, "device/status")
	first.OnConnectionDown = func() bool { return false }
	connectBroker(first)
	b.waitFor(t, "device/status", offline)
	b.waitFor(t, "device/status", online)
}

func TestReconnectingIsNeverImmediate(t *testing.T) {
	backoff := reconnectBackoff()
	for attempt := range 50 {
		if delay := backoff(attempt); delay < time.Second || delay > 2*time.Minute {
			t.Errorf("attempt %d waits %v", attempt, delay)
		}
	}
}

func TestRun(t *testing.T) {
	file := filepath.Join(t.TempDir(), "mqtt.properties")
	write(t, file, "host=127.0.0.1\nport=1\nmqttBaseTopic=smarthome/rpi\ngatewayName=dev\n")
	for _, args := range [][]string{
		{"--unknown"},
		{"--mqtt", "missing"},
		{"--mqtt", file, "--gateway", "missing"},
		{"--mqtt", file, "--deviceTypes", "missing"},
	} {
		if run(args, nil) == nil {
			t.Errorf("%v was accepted", args)
		}
	}

	signals := make(chan os.Signal, 1)
	signals <- syscall.SIGTERM
	if err := run([]string{"--mqtt", file}, signals); err != nil {
		t.Error(err)
	}
}
