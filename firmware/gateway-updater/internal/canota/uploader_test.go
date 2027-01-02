package canota

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"strings"
	"testing"
	"time"
)

// fakeDevice is a simple device with a clock of its own. firmware/stm32-common tests the uploader with the real one.
type fakeDevice struct {
	now      time.Duration
	replies  [][]byte
	slot     uint8
	trial    bool
	size     int
	checksum uint32
	received []byte
	block    []byte
	restarts int

	sendErr, receiveErr error
	silent              map[byte]bool
	change              func(reply []byte) []byte
	onRestart           func()
	onInfo              func()
}

func (d *fakeDevice) Now() time.Time             { return time.Unix(0, 0).Add(d.now) }
func (d *fakeDevice) Sleep(period time.Duration) { d.now += period }

func (d *fakeDevice) Receive(timeout time.Duration) ([]byte, error) {
	if len(d.replies) == 0 {
		d.now += max(timeout, time.Millisecond)
		return nil, d.receiveErr
	}
	reply := d.replies[0]
	d.replies = d.replies[1:]
	return reply, nil
}

func (d *fakeDevice) reply(data ...byte) {
	if d.silent[data[0]] {
		return
	}
	if d.change != nil {
		data = d.change(data)
	}
	d.replies = append(d.replies, data)
}

func (d *fakeDevice) Send(topic uint16, data []byte) error {
	if d.sendErr != nil {
		return d.sendErr
	}
	if topic == dataTopic {
		d.block = append(d.block, data[1:]...)
		if len(d.block) == min(blockSize, d.size-len(d.received)) {
			d.received = append(d.received, d.block...)
			d.block = nil
			d.replyOffset(blockReply)
		}
		return nil
	}
	switch data[0] {
	case infoCommand:
		if d.onInfo != nil {
			d.onInfo()
		}
		trial := byte(0)
		if d.trial {
			trial = 1
		}
		d.reply(infoCommand, 0, 2, d.slot, trial, 1, 2, d.slot)
	case beginCommand:
		d.size = int(binary.LittleEndian.Uint16(data[2:]))
		d.checksum = binary.LittleEndian.Uint32(data[4:])
		d.received = nil
		d.reply(beginCommand, 0)
	case resyncCommand:
		d.block = nil
		d.replyOffset(resyncCommand)
	case endCommand:
		if crc32.ChecksumIEEE(d.received) != d.checksum {
			d.reply(endCommand, 6)
		} else {
			d.reply(endCommand, 0)
		}
	case restartCommand:
		d.restarts++
		if d.onRestart != nil {
			d.onRestart()
		} else {
			d.slot, d.trial = 1-d.slot, true
		}
	case confirmCommand:
		d.trial = false
		d.reply(confirmCommand, 0)
	}
	return nil
}

func (d *fakeDevice) replyOffset(command byte) {
	d.reply(binary.LittleEndian.AppendUint16([]byte{command, 0}, uint16(len(d.received)))...)
}

func (d *fakeDevice) update() error {
	uploader := Uploader{Bus: d, Clock: d, Log: func(string, ...any) {}}
	return uploader.Update(testPackage)
}

var testPackage = Package{Version: "1.2.1", DeviceType: 2, Images: [2][]byte{
	[]byte(strings.Repeat("slot a", 100)), []byte(strings.Repeat("slot b", 150))}}

func TestUpdate(t *testing.T) {
	device := &fakeDevice{}
	for _, slot := range []uint8{1, 0} {
		if err := device.update(); err != nil {
			t.Fatal(err)
		}
		if device.slot != slot || device.trial || string(device.received) != string(testPackage.Images[slot]) {
			t.Errorf("slot %d, on trial %v, received %d bytes", device.slot, device.trial, len(device.received))
		}
	}
}

func TestUpdateContinuesAfterALostReply(t *testing.T) {
	if err := (&fakeDevice{silent: map[byte]bool{blockReply: true}}).update(); err != nil {
		t.Error(err)
	}
}

func TestUpdateIsRepeatedIfTheRestartIsLost(t *testing.T) {
	device := &fakeDevice{}
	device.onRestart = func() {
		if device.restarts == 2 {
			device.slot, device.trial = 1, true
		}
	}
	if err := device.update(); err != nil || device.restarts != 2 {
		t.Errorf("%d restarts, %v", device.restarts, err)
	}
}

func TestUpdateFails(t *testing.T) {
	broken := errors.New("network is down")
	afterRestart := func(change func(d *fakeDevice)) *fakeDevice {
		device := &fakeDevice{}
		device.onRestart = func() {
			device.slot, device.trial = 1, true
			change(device)
		}
		return device
	}
	answer := func(command byte, reply ...byte) func([]byte) []byte {
		return func(data []byte) []byte {
			if data[0] == command {
				return append([]byte{command}, reply...)
			}
			return data
		}
	}
	for name, test := range map[string]struct {
		device   *fakeDevice
		message  string
		rejected bool
	}{
		"no answer":               {&fakeDevice{silent: map[byte]bool{infoCommand: true}}, "does not answer", false},
		"wrong info":              {&fakeDevice{change: answer(infoCommand, 0)}, "unexpected answer", false},
		"another type":            {&fakeDevice{change: answer(infoCommand, 0, 1, 0, 0, 1, 1, 4)}, "another type", false},
		"on trial":                {&fakeDevice{trial: true}, "not confirmed", false},
		"refused":                 {&fakeDevice{change: answer(beginCommand, 2)}, "wrong image size", false},
		"unknown error":           {&fakeDevice{change: answer(beginCommand, 99)}, "error 99", false},
		"flash error":             {&fakeDevice{change: answer(blockReply, 5)}, "flash error", false},
		"no progress":             {losesEveryBlock(), "does not progress", false},
		"wrong offset":            {&fakeDevice{silent: map[byte]bool{blockReply: true}, change: answer(resyncCommand, 0)}, "unexpected answer", false},
		"no offset":               {&fakeDevice{silent: map[byte]bool{blockReply: true, resyncCommand: true}}, "does not answer", false},
		"damaged":                 {&fakeDevice{change: answer(endCommand, 6)}, "damaged", false},
		"cannot send":             {&fakeDevice{sendErr: broken}, broken.Error(), false},
		"cannot receive":          {&fakeDevice{receiveErr: broken, silent: map[byte]bool{infoCommand: true}}, broken.Error(), false},
		"cannot send the image":   {failAfter(beginCommand, func(d *fakeDevice) { d.sendErr = broken }), broken.Error(), false},
		"cannot receive a block":  {&fakeDevice{receiveErr: broken, silent: map[byte]bool{blockReply: true}}, broken.Error(), false},
		"cannot restart":          {failAfter(endCommand, func(d *fakeDevice) { d.sendErr = broken }), broken.Error(), true},
		"restart is ignored":      {&fakeDevice{onRestart: func() {}}, "did not start, version 1.2.0 is running", true},
		"silent after restart":    {afterRestart(func(d *fakeDevice) { d.silent = map[byte]bool{infoCommand: true} }), "after the restart", true},
		"bus fails after restart": {afterRestart(func(d *fakeDevice) { d.sendErr = broken }), broken.Error(), true},
		"confirmation is lost":    {afterRestart(func(d *fakeDevice) { d.silent = map[byte]bool{confirmCommand: true} }), "does not answer", true},
		"not confirmed": {afterRestart(func(d *fakeDevice) { d.change = func(data []byte) []byte { d.trial = true; return data } }),
			"could not be confirmed", true},
		"fails while watched": {failWhileWatched(func(d *fakeDevice) { d.slot = 0 }), "returned to the previous version", true},
		"hangs while watched": {failWhileWatched(func(d *fakeDevice) { d.silent = map[byte]bool{infoCommand: true} }), "does not answer", true},
		"silent after the confirmation": {failAfter(confirmCommand, func(d *fakeDevice) { d.silent = map[byte]bool{infoCommand: true} }),
			"does not answer", true},
	} {
		t.Run(name, func(t *testing.T) {
			err := test.device.update()
			if err == nil || !strings.Contains(err.Error(), test.message) || errors.Is(err, ErrRejected) != test.rejected {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestSecondRestartCannotBeSent(t *testing.T) {
	device := &fakeDevice{}
	device.onRestart = func() {}
	device.onInfo = func() {
		if device.restarts == 1 && device.now >= 10*time.Second {
			device.sendErr = errors.New("network is down")
		}
	}
	if err := device.update(); !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "network is down") {
		t.Errorf("got %v", err)
	}
}

func failAfter(command byte, fail func(d *fakeDevice)) *fakeDevice {
	device := &fakeDevice{}
	device.change = func(reply []byte) []byte {
		if reply[0] == command {
			fail(device)
		}
		return reply
	}
	return device
}

func losesEveryBlock() *fakeDevice {
	device := &fakeDevice{}
	device.change = func(reply []byte) []byte {
		if reply[0] == blockReply {
			device.received = nil
			return []byte{blockReply, 0, 0, 0}
		}
		return reply
	}
	return device
}

func failWhileWatched(fail func(d *fakeDevice)) *fakeDevice {
	device := &fakeDevice{}
	questions := 0
	device.onInfo = func() {
		if device.restarts > 0 {
			if questions++; questions == 10 {
				fail(device)
			}
		}
	}
	return device
}
