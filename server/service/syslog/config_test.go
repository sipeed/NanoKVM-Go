package syslog

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfigIsDisabled(t *testing.T) {
	config := DefaultConfig()

	if config.Enabled {
		t.Fatal("forwarding must be off by default")
	}
	if config.Protocol != ProtocolUDP || config.Port != 514 {
		t.Fatalf("unexpected defaults: %+v", config)
	}
	if err := config.Validate(); err != nil {
		t.Fatalf("default config must be valid: %v", err)
	}
}

func TestValidate(t *testing.T) {
	valid := []Config{
		{Enabled: true, Host: "192.0.2.10", Port: 514, Protocol: ProtocolUDP},
		{Enabled: true, Host: "2001:db8::10", Port: 514, Protocol: ProtocolTCP},
		{Enabled: true, Host: "[2001:db8::10]", Port: 6514, Protocol: ProtocolTLS},
		{Enabled: true, Host: "fe80::1%eth0", Port: 514, Protocol: ProtocolUDP},
		{Enabled: true, Host: "logs.example.org", Port: 1, Protocol: ProtocolTCP},
		{Enabled: true, Host: "logs.example.org.", Port: 65535, Protocol: ProtocolTCP},
		{Enabled: false, Host: "", Port: 514, Protocol: ProtocolUDP},
	}
	for _, config := range valid {
		if err := config.Validate(); err != nil {
			t.Errorf("Validate(%+v) = %v, want nil", config, err)
		}
	}

	invalid := []Config{
		{Enabled: true, Host: "", Port: 514, Protocol: ProtocolUDP},
		{Enabled: true, Host: "host", Port: 0, Protocol: ProtocolUDP},
		{Enabled: true, Host: "host", Port: 65536, Protocol: ProtocolUDP},
		{Enabled: true, Host: "host", Port: 514, Protocol: "http"},
		{Enabled: true, Host: "host", Port: 514, Protocol: ""},
		{Enabled: true, Host: "two words", Port: 514, Protocol: ProtocolUDP},
		{Enabled: true, Host: "host/path", Port: 514, Protocol: ProtocolUDP},
		{Enabled: true, Host: "user@host", Port: 514, Protocol: ProtocolUDP},
		{Enabled: true, Host: "host:514", Port: 514, Protocol: ProtocolUDP},
		{Enabled: true, Host: "host\n", Port: 514, Protocol: ProtocolUDP},
		{Enabled: false, Host: "bad host", Port: 514, Protocol: ProtocolUDP},
	}
	for _, config := range invalid {
		if err := config.Validate(); err == nil {
			t.Errorf("Validate(%+v) = nil, want an error", config)
		}
	}
}

func TestAddressHandlesBracketsAndIPv6(t *testing.T) {
	cases := map[string]string{
		"192.0.2.10":     "192.0.2.10:514",
		"2001:db8::10":   "[2001:db8::10]:514",
		"[2001:db8::10]": "[2001:db8::10]:514",
		"logs.example":   "logs.example:514",
	}
	for host, want := range cases {
		config := Config{Host: host, Port: 514}
		if got := config.address(); got != want {
			t.Errorf("address(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestLoadMissingFileReturnsDefault(t *testing.T) {
	config, err := LoadConfig(filepath.Join(t.TempDir(), "syslog.json"))
	if err != nil {
		t.Fatal(err)
	}
	if config != DefaultConfig() {
		t.Fatalf("got %+v", config)
	}
}

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "syslog.json")
	want := Config{Enabled: true, Host: "2001:db8::10", Port: 6514, Protocol: ProtocolTLS}

	if err := SaveConfig(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("temporary file left behind: %v", entries)
	}
}

func TestLoadRejectsBrokenOrInvalidFile(t *testing.T) {
	for _, content := range []string{"{", `{"enabled":true,"host":"","port":514,"protocol":"udp"}`} {
		path := filepath.Join(t.TempDir(), "syslog.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		config, err := LoadConfig(path)
		if err == nil {
			t.Fatalf("LoadConfig(%q) returned no error", content)
		}
		if config.Enabled {
			t.Fatalf("a rejected file must not enable forwarding: %+v", config)
		}
	}
}
