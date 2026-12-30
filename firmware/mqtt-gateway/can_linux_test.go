package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"testing"

	"golang.org/x/sys/unix"
)

func TestLinuxSocket(t *testing.T) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	sender := linuxSocket{os.NewFile(uintptr(fds[0]), "sender")}
	receiver := linuxSocket{os.NewFile(uintptr(fds[1]), "receiver")}
	defer receiver.close()

	if err := sender.send(Message{TopicID: 15, DeviceID: 5, Data: []byte{1, 2}}); err != nil {
		t.Fatal(err)
	}
	expectFrame(t, receiver)
	sender.close()
	if _, err := receiver.receive(); !errors.Is(err, io.EOF) {
		t.Errorf("got %v after closing the connection", err)
	}
}

func TestSendingToABlockedBusTimesOut(t *testing.T) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fds[1])
	if err := limitSendBuffer(fds[0]); err != nil {
		t.Fatal(err)
	}
	sender := linuxSocket{os.NewFile(uintptr(fds[0]), "sender")}
	defer sender.close()

	for sent := range 20 {
		if err := sender.send(Message{}); err != nil {
			if !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Errorf("got %v", err)
			}
			t.Logf("%d frames were waiting", sent)
			return
		}
	}
	t.Error("too many frames were waiting")
}

func TestMissingCANInterface(t *testing.T) {
	if _, err := openCANSender("missing"); err == nil {
		t.Error("a missing interface was opened")
	}
}

func TestVirtualCAN(t *testing.T) {
	name := os.Getenv("TEST_CAN_INTERFACE")
	if name == "" {
		t.Skip("TEST_CAN_INTERFACE is not set")
	}
	receiver, err := openCANReceiver()
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.close()
	if output, err := exec.Command("cansend", name, "000F0005#0102").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	expectFrame(t, receiver)

	sender, err := openCANSender(name)
	if err != nil {
		t.Fatal(err)
	}
	defer sender.close()
	if err := sender.send(Message{TopicID: 15, DeviceID: 5, Data: []byte{1}}); err != nil {
		t.Error(err)
	}
}

func expectFrame(t *testing.T, receiver canSocket) {
	t.Helper()
	message, err := receiver.receive()
	if err != nil {
		t.Fatal(err)
	}
	if message.TopicID != 15 || message.DeviceID != 5 || string(message.Data) != "\x01\x02" {
		t.Errorf("got %v", message)
	}
}
