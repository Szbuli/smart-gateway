// Package canota updates the firmware of the CAN devices. docs/can-ota.md describes the protocol.
package canota

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"time"
)

const (
	commandTopic = iota
	dataTopic
	replyTopic
)

const (
	infoCommand    = 1
	beginCommand   = 2
	resyncCommand  = 3
	endCommand     = 4
	restartCommand = 5
	confirmCommand = 6
	blockReply     = 16
)

const (
	blockSize       = 256
	frameData       = 7
	infoSize        = 8
	offsetSize      = 4
	commandAttempts = 5
	maxFailures     = 10
	watchSeconds    = 20
)

// ErrRejected means that the new firmware was started, but the device returns to the previous one.
var ErrRejected = errors.New("firmware rejected")

var (
	errNoAnswer = errors.New("the device does not answer")

	statusMessages = map[byte]string{
		1: "the package is for another type of device",
		2: "wrong image size",
		3: "the running firmware is not confirmed yet, try again in two minutes",
		4: "no update is in progress",
		5: "flash error",
		6: "the received image is damaged",
	}
)

type Bus interface {
	Send(topic uint16, data []byte) error
	// Receive returns nil if no reply arrives in time.
	Receive(timeout time.Duration) ([]byte, error)
}

type Clock interface {
	Now() time.Time
	Sleep(time.Duration)
}

type Info struct {
	DeviceType uint8
	Slot       uint8
	OnTrial    bool
	Version    string
}

type Uploader struct {
	Bus   Bus
	Clock Clock
	Log   func(format string, values ...any)
}

func (u *Uploader) Info() (Info, error) {
	return u.info(commandAttempts)
}

func (u *Uploader) info(attempts int) (Info, error) {
	reply, err := u.command([]byte{infoCommand}, time.Second, attempts)
	if err != nil {
		return Info{}, err
	}
	if len(reply) != infoSize {
		return Info{}, errors.New("unexpected answer")
	}
	return Info{
		DeviceType: reply[2],
		Slot:       reply[3],
		OnTrial:    reply[4] != 0,
		Version:    fmt.Sprintf("%d.%d.%d", reply[5], reply[6], reply[7]),
	}, nil
}

func (u *Uploader) Update(firmware Package) error {
	before, err := u.Info()
	if err != nil {
		return err
	}
	if before.DeviceType != firmware.DeviceType {
		return errors.New(statusMessages[1])
	}
	if before.OnTrial {
		return errors.New(statusMessages[3])
	}
	target := 1 - before.Slot&1
	image := firmware.Images[target]
	u.Log("running version %s, sending %s (%d bytes)", before.Version, firmware.Version, len(image))

	begin := []byte{beginCommand, firmware.DeviceType}
	begin = binary.LittleEndian.AppendUint16(begin, uint16(len(image)))
	begin = binary.LittleEndian.AppendUint32(begin, crc32.ChecksumIEEE(image))
	if _, err := u.command(begin, time.Second, commandAttempts); err != nil {
		return err
	}
	if err := u.sendImage(image); err != nil {
		return err
	}
	if _, err := u.command([]byte{endCommand}, 2*time.Second, commandAttempts); err != nil {
		return err
	}

	u.Log("restarting the device")
	if err := u.startAndConfirm(target); err != nil {
		return fmt.Errorf("%w: %w", ErrRejected, err)
	}
	return nil
}

func (u *Uploader) sendImage(image []byte) error {
	offset, failures := 0, 0
	for offset < len(image) {
		block := image[offset:min(offset+blockSize, len(image))]
		for start := 0; start < len(block); start += frameData {
			frame := append([]byte{byte(start / frameData)}, block[start:min(start+frameData, len(block))]...)
			if err := u.Bus.Send(dataTopic, frame); err != nil {
				return err
			}
		}
		next, err := u.nextOffset()
		if err != nil {
			return err
		}
		if next > offset {
			failures = 0
		} else if failures++; failures > maxFailures {
			return errors.New("the transfer does not progress")
		}
		offset = next
	}
	return nil
}

func (u *Uploader) nextOffset() (int, error) {
	reply, err := u.waitForReply(blockReply, 500*time.Millisecond)
	if err != nil {
		return 0, err
	}
	if len(reply) != offsetSize {
		if reply, err = u.command([]byte{resyncCommand}, time.Second, commandAttempts); err != nil {
			return 0, err
		}
		if len(reply) != offsetSize {
			return 0, errors.New("unexpected answer")
		}
	}
	return int(binary.LittleEndian.Uint16(reply[2:])), nil
}

func (u *Uploader) startAndConfirm(target uint8) error {
	if err := u.start(target); err != nil {
		return err
	}
	for range watchSeconds {
		u.Clock.Sleep(time.Second)
		info, err := u.info(3)
		if err != nil {
			return err
		}
		if info.Slot != target {
			return errors.New("the new firmware failed, the device returned to the previous version")
		}
	}
	if _, err := u.command([]byte{confirmCommand}, time.Second, commandAttempts); err != nil {
		return err
	}
	after, err := u.Info()
	if err != nil {
		return err
	}
	if after.Slot != target || after.OnTrial {
		return errors.New("the new firmware could not be confirmed")
	}
	u.Log("version %s is installed", after.Version)
	return nil
}

// start never repeats the restart without knowing which firmware runs: a second restart would end the trial of the new one.
func (u *Uploader) start(target uint8) error {
	restart := func() error { return u.Bus.Send(commandTopic, []byte{restartCommand}) }
	if err := restart(); err != nil {
		return err
	}
	sent := u.Clock.Now()
	answered, deadline := sent, sent.Add(45*time.Second)
	running, old := false, Info{}
	for {
		u.Clock.Sleep(time.Second)
		if running && u.Clock.Now().After(sent.Add(10*time.Second)) {
			if err := restart(); err != nil {
				return err
			}
			sent = u.Clock.Now()
		}
		info, err := u.info(1)
		if err != nil && !errors.Is(err, errNoAnswer) {
			return err
		}
		running = err == nil
		if running {
			if info.Slot == target {
				return nil
			}
			old = info
			// a planned restart is much shorter, this was the watchdog
			if u.Clock.Now().After(answered.Add(15 * time.Second)) {
				deadline = time.Time{}
			}
			answered = u.Clock.Now()
		}
		if u.Clock.Now().After(deadline) {
			if running {
				return fmt.Errorf("the new firmware did not start, version %s is running", old.Version)
			}
			return errors.New("the device does not answer after the restart, it returns to the previous version within two minutes")
		}
	}
}

func (u *Uploader) command(data []byte, timeout time.Duration, attempts int) ([]byte, error) {
	for range attempts {
		if err := u.Bus.Send(commandTopic, data); err != nil {
			return nil, err
		}
		reply, err := u.waitForReply(data[0], timeout)
		if reply != nil || err != nil {
			return reply, err
		}
	}
	return nil, errNoAnswer
}

func (u *Uploader) waitForReply(command byte, timeout time.Duration) ([]byte, error) {
	deadline := u.Clock.Now().Add(timeout)
	for {
		reply, err := u.Bus.Receive(deadline.Sub(u.Clock.Now()))
		if err != nil {
			return nil, err
		}
		if len(reply) >= 2 && reply[0] == command {
			if status := reply[1]; status != 0 {
				if message, known := statusMessages[status]; known {
					return nil, errors.New(message)
				}
				return nil, fmt.Errorf("error %d", status)
			}
			return reply, nil
		}
		if !u.Clock.Now().Before(deadline) {
			return nil, nil
		}
	}
}
