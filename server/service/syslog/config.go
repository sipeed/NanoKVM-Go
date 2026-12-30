// Package syslog forwards the device's logs to a remote syslog receiver
// (RFC 5424 over UDP, TCP or TLS). It is off by default and keeps its queue in
// memory: the only write to storage is saving the settings.
package syslog

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ConfigFile holds the forwarding settings.
const ConfigFile = "/etc/kvm/syslog.json"

const (
	ProtocolUDP = "udp"
	ProtocolTCP = "tcp"
	ProtocolTLS = "tls"

	defaultPort = 514
)

var hostNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_-]*)(\.[A-Za-z0-9_-]+)*\.?$`)

// Config is the stored form of the forwarding settings.
type Config struct {
	Enabled  bool   `json:"enabled"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

// DefaultConfig is used until settings are saved: forwarding is off.
func DefaultConfig() Config {
	return Config{Port: defaultPort, Protocol: ProtocolUDP}
}

// Validate reports the first setting that cannot be used.
func (c Config) Validate() error {
	switch c.Protocol {
	case ProtocolUDP, ProtocolTCP, ProtocolTLS:
	default:
		return errors.New("protocol must be udp, tcp or tls")
	}
	if c.Port < 1 || c.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	if c.Host == "" {
		if c.Enabled {
			return errors.New("server is required")
		}
		return nil
	}
	if !validHost(c.Host) {
		return errors.New("server must be a host name or an IP address")
	}
	return nil
}

func validHost(host string) bool {
	if _, err := netip.ParseAddr(unbracket(host)); err == nil {
		return true
	}
	return len(host) <= 253 && hostNamePattern.MatchString(host)
}

func unbracket(host string) string {
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		return host[1 : len(host)-1]
	}
	return host
}

// address is the dial target; it brackets IPv6 addresses.
func (c Config) address() string {
	return net.JoinHostPort(unbracket(c.Host), strconv.Itoa(c.Port))
}

// LoadConfig reads the settings. A missing file yields the defaults; a file
// that cannot be used yields the defaults and an error.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), nil
	}
	if err != nil {
		return DefaultConfig(), err
	}

	config := DefaultConfig()
	if err := json.Unmarshal(data, &config); err != nil {
		return DefaultConfig(), fmt.Errorf("parse %s: %w", path, err)
	}
	if err := config.Validate(); err != nil {
		return DefaultConfig(), fmt.Errorf("%s: %w", path, err)
	}
	return config, nil
}

// SaveConfig replaces the settings file atomically.
func SaveConfig(path string, config Config) error {
	data, err := json.Marshal(config)
	if err != nil {
		return err
	}

	// CreateTemp creates the file with mode 0600.
	file, err := os.CreateTemp(filepath.Dir(path), ".syslog-*.json")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()

	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
