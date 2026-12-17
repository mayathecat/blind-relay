package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"time"
)

// Config is the relay's configuration file.
type Config struct {
	Listen           string   `json:"listen"`
	PassesFile       string   `json:"passes_file"`
	HandshakeTimeout Duration `json:"handshake_timeout"`
	PingInterval     Duration `json:"ping_interval"`
	PongTimeout      Duration `json:"pong_timeout"`
	WriteTimeout     Duration `json:"write_timeout"` // a slower peer is disconnected
	MaxFrameBytes    int64    `json:"max_frame_bytes"`

	ChannelBytesPerMinute    int64 `json:"channel_bytes_per_minute"`  // each direction
	ChannelFramesPerSecond   int64 `json:"channel_frames_per_second"` // each direction
	HandshakesPerIPPerMinute int64 `json:"handshakes_per_ip_per_minute"`
	ConnectionsPerIP         int64 `json:"connections_per_ip"`
	MaxChannels              int64 `json:"max_channels"`
}

// Duration is a time.Duration written as a string in JSON, e.g. "25s".
type Duration time.Duration

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return errors.New(`duration must be a string such as "5s"`)
	}
	v, err := time.ParseDuration(s)
	*d = Duration(v)
	return err
}

// DefaultConfig returns the values from the spec.
func DefaultConfig() Config {
	return Config{
		Listen:           "127.0.0.1:8080",
		PassesFile:       "/etc/relay/passes",
		HandshakeTimeout: Duration(5 * time.Second),
		PingInterval:     Duration(25 * time.Second),
		PongTimeout:      Duration(10 * time.Second),
		WriteTimeout:     Duration(10 * time.Second),
		MaxFrameBytes:    1 << 20,

		ChannelBytesPerMinute:    50 << 20,
		ChannelFramesPerSecond:   100,
		HandshakesPerIPPerMinute: 30,
		ConnectionsPerIP:         20,
		MaxChannels:              1000,
	}
}

// ParseConfig reads a config file; missing fields keep their defaults.
func ParseConfig(data []byte) (Config, error) {
	cfg := DefaultConfig()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, err
	}
	return cfg, validate(cfg)
}

// LoadConfig reads the config file at path.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	cfg, err := ParseConfig(data)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

func validate(c Config) error {
	host, _, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return errors.New("listen: must be a loopback IP (Caddy is in front)")
	}
	if c.PassesFile == "" {
		return errors.New("passes_file: required")
	}
	for name, d := range map[string]Duration{
		"handshake_timeout": c.HandshakeTimeout,
		"ping_interval":     c.PingInterval,
		"pong_timeout":      c.PongTimeout,
		"write_timeout":     c.WriteTimeout,
	} {
		if d <= 0 {
			return fmt.Errorf("%s: must be positive", name)
		}
	}
	for name, n := range map[string]int64{
		"max_frame_bytes":              c.MaxFrameBytes,
		"channel_bytes_per_minute":     c.ChannelBytesPerMinute,
		"channel_frames_per_second":    c.ChannelFramesPerSecond,
		"handshakes_per_ip_per_minute": c.HandshakesPerIPPerMinute,
		"connections_per_ip":           c.ConnectionsPerIP,
		"max_channels":                 c.MaxChannels,
	} {
		if n <= 0 {
			return fmt.Errorf("%s: must be positive", name)
		}
	}
	return nil
}
