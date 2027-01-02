// Command testpipe runs an update for firmware/stm32-common/tests/ota_tests.py. The CAN bus and the clock are on the other
// end of the standard input and output: every line that it prints is a request, and the answer starts with the time.
package main

import (
	"bufio"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Szbuli/smarthome/firmware/gateway-updater/internal/canota"
)

type pipe struct {
	input *bufio.Scanner
	now   time.Time
}

func (p *pipe) request(format string, values ...any) []byte {
	fmt.Printf(format+"\n", values...)
	if !p.input.Scan() {
		os.Exit(1)
	}
	now, reply, _ := strings.Cut(p.input.Text(), " ")
	elapsed, err := time.ParseDuration(now)
	if err != nil {
		panic(err)
	}
	p.now = time.Unix(0, 0).Add(elapsed)
	data, err := hex.DecodeString(reply)
	if err != nil {
		panic(err)
	}
	if len(data) == 0 {
		return nil
	}
	return data
}

func (p *pipe) Send(topic uint16, data []byte) error {
	p.request("send %d %x", topic, data)
	return nil
}

func (p *pipe) Receive(timeout time.Duration) ([]byte, error) {
	return p.request("receive %f", timeout.Seconds()), nil
}

func (p *pipe) Now() time.Time { return p.now }

func (p *pipe) Sleep(duration time.Duration) { p.request("sleep %f", duration.Seconds()) }

func main() {
	content, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	firmware, err := canota.ReadPackage(content)
	if err != nil {
		panic(err)
	}
	p := &pipe{input: bufio.NewScanner(os.Stdin), now: time.Unix(0, 0)}
	p.Sleep(0)
	uploader := canota.Uploader{Bus: p, Clock: p, Log: func(string, ...any) {}}
	switch err := uploader.Update(firmware); {
	case err == nil:
		fmt.Println("done")
	case errors.Is(err, canota.ErrRejected):
		fmt.Println("rejected", err)
	default:
		fmt.Println("error", err)
	}
}
