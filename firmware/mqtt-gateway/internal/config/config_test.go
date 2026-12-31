package config

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, file, content string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidFiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	deviceTypes := func() error { _, err := ReadDeviceTypes(file); return err }
	settings := func() error { _, err := ReadSettings(file); return err }
	for name, read := range map[string]func() error{"device types": deviceTypes, "settings": settings} {
		if read() == nil {
			t.Errorf("%s: a missing file was accepted", name)
		}
	}

	for _, test := range []struct {
		content string
		read    func() error
	}{
		{"{", deviceTypes},
		{"host=a", settings},
		{"host=a\nport=8883 \nmqttBaseTopic=b\ngatewayName=c", settings},
		{`host=\u12`, settings},
		{`host=\u12x4`, settings},
		{`\u12=a`, settings},
	} {
		writeFile(t, file, test.content)
		if test.read() == nil {
			t.Errorf("%q was accepted", test.content)
		}
	}
}

func TestProperties(t *testing.T) {
	file := filepath.Join(t.TempDir(), "mqtt.properties")
	writeFile(t, file, "# broker\r\n! old\r\nhost=broker.example\r\nport : 8883\n  username user\n"+
		`password=a\\b=c#d\u0021\:\ `+"\n"+
		"mqttBaseTopic=smarthome/\\\n    rpi\n\ngatewayName = dev")
	settings, err := ReadSettings(file)
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{Host: "broker.example", Port: "8883", Username: "user", Password: `a\b=c#d!: `,
		BaseTopic: "smarthome/rpi", GatewayName: "dev"}
	if settings != want {
		t.Errorf("got %+v", settings)
	}

	writeFile(t, file, "host=a\nport=1\nmqttBaseTopic=b\ngatewayName=c\npassword=\xe9\\u0151\\ud83d\\ude00")
	if settings, err = ReadSettings(file); err != nil || settings.Password != "éő😀" {
		t.Errorf("got %q, %v", settings.Password, err)
	}

	values, err := parseJavaProperties(`a\ b\=c=\t\n\r\f\x` + "\nempty\nlast=1\\")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"a b=c": "\t\n\r\fx", "empty": "", "last": "1"}; !maps.Equal(values, want) {
		t.Errorf("got %q", values)
	}
}
