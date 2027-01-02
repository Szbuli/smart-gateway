package canota

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func archive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range files {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		file.Write([]byte(content))
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

const manifest = `{"name": "relay-controller", "version": "1.2.0", "deviceType": 2}`

func TestReadPackage(t *testing.T) {
	firmware, err := ReadPackage(archive(t, map[string]string{"manifest.json": manifest, "slot_a.bin": "a", "slot_b.bin": "b"}))
	if err != nil {
		t.Fatal(err)
	}
	if firmware.Name != "relay-controller" || firmware.Version != "1.2.0" || firmware.DeviceType != 2 ||
		string(firmware.Images[0]) != "a" || string(firmware.Images[1]) != "b" {
		t.Errorf("got %v", firmware)
	}
}

func TestInvalidPackages(t *testing.T) {
	for name, content := range map[string][]byte{
		"not an archive": []byte("Not Found"),
		"no manifest":    archive(t, map[string]string{"slot_a.bin": "a", "slot_b.bin": "b"}),
		"wrong manifest": archive(t, map[string]string{"manifest.json": "{", "slot_a.bin": "a", "slot_b.bin": "b"}),
		"one slot":       archive(t, map[string]string{"manifest.json": manifest, "slot_a.bin": "a"}),
		"too large": archive(t, map[string]string{"manifest.json": manifest, "slot_a.bin": "a",
			"slot_b.bin": strings.Repeat("b", maxImageSize+1)}),
	} {
		if _, err := ReadPackage(content); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
