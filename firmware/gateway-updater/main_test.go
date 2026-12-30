package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
		"resource-monitor/settings.ini": "[mqtt]\nhost = 127.0.0.1\nport = 1\nbaseTopic = test/\n[rpi]\ndeviceName = dev\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestSignals(t *testing.T) {
	dir := newServiceDir(t)
	installFakeDocker(t, mountsOf(t, dir))
	downloads := make(chan struct{}, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		downloads <- struct{}{}
		w.Write([]byte("old"))
	}))
	defer server.Close()
	t.Setenv("COMPOSE_URL", server.URL)

	signals := make(chan os.Signal, 1)
	stopped := make(chan error, 1)
	go func() { stopped <- serve(dir, signals) }()

	signals <- syscall.SIGHUP
	select {
	case <-downloads:
	case err := <-stopped:
		t.Fatalf("stopped after SIGHUP: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("SIGHUP did not start an update")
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
