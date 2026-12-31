package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestRun(t *testing.T) {
	file := filepath.Join(t.TempDir(), "mqtt.properties")
	writeFile(t, file, "host=127.0.0.1\nport=1\nmqttBaseTopic=smarthome/rpi\ngatewayName=dev\n")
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
