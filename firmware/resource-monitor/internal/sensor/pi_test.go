package sensor

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func fileWith(t *testing.T, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func expectValues(t *testing.T, sensor Sensor, want ...float64) {
	t.Helper()
	got, err := sensor.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) || len(got) != len(sensor.Quantities()) {
		t.Fatalf("read %v, expected %v", got, want)
	}
	for i := range want {
		if math.Abs(got[i]-want[i]) > 1e-9 {
			t.Errorf("%s is %v, expected %v", sensor.Quantities()[i].ID, got[i], want[i])
		}
	}
}

func TestPi(t *testing.T) {
	expectValues(t, coreTemperature(fileWith(t, "48312\n")), 48.312)
	expectValues(t, coreLoad(fileWith(t, "0.25 1.50 0.59 1/210 4711\n")), 150)
}

func TestPiErrors(t *testing.T) {
	for name, sensor := range map[string]Sensor{
		"no temperature":      coreTemperature(fileWith(t, "")),
		"invalid temperature": coreTemperature(fileWith(t, "hot")),
		"missing file":        coreTemperature("missing"),
		"short load":          coreLoad(fileWith(t, "0.25")),
		"no disk":             piSensor{read: func() (float64, error) { return 0, errors.New("no disk") }},
	} {
		if values, err := sensor.Read(); err == nil {
			t.Errorf("%s: read %v", name, values)
		}
	}
}

func TestUsedPercentIgnoresReservedBlocks(t *testing.T) {
	if got := usedPercent(1000, 300, 200); math.Abs(got-700.0/900*100) > 1e-9 {
		t.Errorf("used %v%%", got)
	}
}
