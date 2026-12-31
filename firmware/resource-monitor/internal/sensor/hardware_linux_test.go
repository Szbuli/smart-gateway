package sensor

import "testing"

func TestDiskUsage(t *testing.T) {
	values, err := NewDiskUsage().Read()
	if err != nil || values[0] <= 0 || values[0] > 100 {
		t.Errorf("used %v%%, %v", values, err)
	}
	if _, err := diskUsage("/missing"); err == nil {
		t.Error("read the usage of a missing directory")
	}
}

func TestMissingGPIOChip(t *testing.T) {
	if _, err := requestPin("missing", 0, func() {}); err == nil {
		t.Error("opened a missing chip")
	}
}
