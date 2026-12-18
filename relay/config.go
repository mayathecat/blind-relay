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
	StateFile        string   `json:"state_file"`   // relay passes and invites
	AdminSocket      string   `json:"admin_socket"` // for "relay admin"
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

	RedeemFailuresPerIPPerHour int64 `json:"redeem_failures_per_ip_per_hour"`
	RedeemFailuresPerHour      int64 `json:"redeem_failures_per_hour"` // from all IPs
	RedeemMaxBodyBytes         int64 `json:"redeem_max_body_bytes"`

	InviteExpiry      Duration `json:"invite_expiry"`       // default for "relay admin invite"
	InviteMaxExpiry   Duration `json:"invite_max_expiry"`   // longest allowed
	StateSaveInterval Duration `json:"state_save_interval"` // how often pass uses are saved
	PruneInterval     Duration `json:"prune_interval"`
	PruneAfter        Duration `json:"prune_after"` // ended invites and revoked passes are kept this long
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

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

// DefaultConfig returns the values from the spec.
func DefaultConfig() Config {
	return Config{
		Listen:           "127.0.0.1:8080",
		StateFile:        "/var/lib/relay/state.json",
		AdminSocket:      "/run/relay/admin.sock",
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

		RedeemFailuresPerIPPerHour: 10,
		RedeemFailuresPerHour:      100,
		RedeemMaxBodyBytes:         1024,

		InviteExpiry:      Duration(7 * 24 * time.Hour),
		InviteMaxExpiry:   Duration(30 * 24 * time.Hour),
		StateSaveInterval: Duration(time.Hour),
		PruneInterval:     Duration(24 * time.Hour),
		PruneAfter:        Duration(30 * 24 * time.Hour),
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
	if c.StateFile == "" || c.AdminSocket == "" {
		return errors.New("state_file and admin_socket: required")
	}
	if c.InviteExpiry > c.InviteMaxExpiry {
		return errors.New("invite_expiry: longer than invite_max_expiry")
	}
	for name, d := range map[string]Duration{
		"handshake_timeout":   c.HandshakeTimeout,
		"ping_interval":       c.PingInterval,
		"pong_timeout":        c.PongTimeout,
		"write_timeout":       c.WriteTimeout,
		"invite_expiry":       c.InviteExpiry,
		"invite_max_expiry":   c.InviteMaxExpiry,
		"state_save_interval": c.StateSaveInterval,
		"prune_interval":      c.PruneInterval,
		"prune_after":         c.PruneAfter,
	} {
		if d <= 0 {
			return fmt.Errorf("%s: must be positive", name)
		}
	}
	for name, n := range map[string]int64{
		"max_frame_bytes":                 c.MaxFrameBytes,
		"channel_bytes_per_minute":        c.ChannelBytesPerMinute,
		"channel_frames_per_second":       c.ChannelFramesPerSecond,
		"handshakes_per_ip_per_minute":    c.HandshakesPerIPPerMinute,
		"connections_per_ip":              c.ConnectionsPerIP,
		"max_channels":                    c.MaxChannels,
		"redeem_failures_per_ip_per_hour": c.RedeemFailuresPerIPPerHour,
		"redeem_failures_per_hour":        c.RedeemFailuresPerHour,
		"redeem_max_body_bytes":           c.RedeemMaxBodyBytes,
	} {
		if n <= 0 {
			return fmt.Errorf("%s: must be positive", name)
		}
	}
	return nil
}
