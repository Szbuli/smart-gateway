package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func newServiceDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "resource-monitor"), 0o755); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{
		".env":                          "",
		currentFile:                     "old",
		updaterFiles.current:            "old",
		"resource-monitor/settings.ini": "[mqtt]\nhost = 127.0.0.1\nport = 1\nbaseTopic = test/\n[rpi]\ndeviceName = dev\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestSignals(t *testing.T) {
	var updated atomic.Bool
	dir := newServiceDir(t)
	calls := installFakeDocker(t, mountsOf(t, dir))
	downloads := make(chan string, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		downloads <- r.URL.Path
		if r.URL.Path == "/docker-compose.updater.yaml" && updated.Load() {
			w.Write([]byte("new"))
			return
		}
		w.Write([]byte("old"))
	}))
	defer server.Close()
	t.Setenv("SOURCE_URL", server.URL)

	signals := make(chan os.Signal)
	stopped := make(chan error, 1)
	go func() { stopped <- serve(dir, signals) }()

	for _, update := range []bool{false, true} {
		updated.Store(update)
		signals <- syscall.SIGHUP
		for _, expected := range []string{"/docker-compose.yaml", "/docker-compose.updater.yaml"} {
			select {
			case file := <-downloads:
				if file != expected {
					t.Errorf("downloaded %s, expected %s", file, expected)
				}
			case err := <-stopped:
				t.Fatalf("stopped after SIGHUP: %v", err)
			case <-time.After(20 * time.Second):
				t.Fatal("SIGHUP did not start an update")
			}
		}
	}

	signals <- syscall.SIGTERM
	select {
	case err := <-stopped:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("SIGTERM did not stop the updater")
	}
	content, _ := os.ReadFile(calls)
	if helpers := strings.Count(string(content), "run --detach --name gateway-updater-helper"); helpers != 1 {
		t.Errorf("started the helper %d times:\n%s", helpers, content)
	}
}

func TestServiceDoesNotStart(t *testing.T) {
	t.Run("without settings", func(t *testing.T) {
		if err := serve(t.TempDir(), nil); err == nil {
			t.Error("expected an error")
		}
	})
	t.Run("without docker", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if err := serve(newServiceDir(t), nil); err == nil {
			t.Error("expected an error")
		}
	})
	t.Run("with a wrong check time", func(t *testing.T) {
		t.Setenv("CHECK_TIME", "soon")
		if err := serve(newServiceDir(t), nil); err == nil {
			t.Error("expected an error")
		}
	})
}

func TestUnknownCommand(t *testing.T) {
	for _, args := range [][]string{{"replace"}, {"can"}} {
		if err := runCommand(t.TempDir(), args); !errors.Is(err, errUsage) {
			t.Errorf("%v: error is %v", args, err)
		}
	}
}

func TestEnvironment(t *testing.T) {
	t.Setenv("CHECK_TIME", "")
	if value := envOr("CHECK_TIME", "default"); value != "default" {
		t.Errorf("value is %s", value)
	}
	if value, err := durationOr("CHECK_TIME", time.Minute); err != nil || value != time.Minute {
		t.Errorf("value is %s, %v", value, err)
	}
	t.Setenv("CHECK_TIME", "10s")
	if value := envOr("CHECK_TIME", "default"); value != "10s" {
		t.Errorf("value is %s", value)
	}
	if value, err := durationOr("CHECK_TIME", time.Minute); err != nil || value != 10*time.Second {
		t.Errorf("value is %s, %v", value, err)
	}
}
