package relay

import (
	"testing"
	"time"
)

func TestParseConfigDefaults(t *testing.T) {
	cfg, err := ParseConfig([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg != DefaultConfig() {
		t.Fatalf("cfg = %+v", cfg)
	}
	if cfg.HandshakeTimeout != Duration(5*time.Second) || cfg.PingInterval != Duration(25*time.Second) ||
		cfg.PongTimeout != Duration(10*time.Second) || cfg.MaxFrameBytes != 1<<20 ||
		cfg.ChannelBytesPerMinute != 50*1024*1024 || cfg.ChannelFramesPerSecond != 100 ||
		cfg.HandshakesPerIPPerMinute != 30 || cfg.ConnectionsPerIP != 20 || cfg.MaxChannels != 1000 {
		t.Fatalf("defaults differ from the spec: %+v", cfg)
	}
}

func TestParseConfigOverrides(t *testing.T) {
	cfg, err := ParseConfig([]byte(`{"listen":"[::1]:9000","passes_file":"p","ping_interval":"1.5s"}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != "[::1]:9000" || cfg.PassesFile != "p" || cfg.PingInterval != Duration(1500*time.Millisecond) {
		t.Fatalf("cfg = %+v", cfg)
	}
	if cfg.PongTimeout != DefaultConfig().PongTimeout {
		t.Fatalf("unset field lost its default: %+v", cfg)
	}
}

func TestParseConfigRejects(t *testing.T) {
	for _, data := range []string{
		`not json`,
		`{"pingInterval":"1s"}`,
		`{"ping_interval":25}`,
		`{"ping_interval":"soon"}`,
		`{"ping_interval":"0s"}`,
		`{"pong_timeout":"-1s"}`,
		`{"max_frame_bytes":0}`,
		`{"channel_bytes_per_minute":0}`,
		`{"channel_frames_per_second":-1}`,
		`{"handshakes_per_ip_per_minute":0}`,
		`{"connections_per_ip":0}`,
		`{"max_channels":0}`,
		`{"passes_file":""}`,
		`{"listen":"0.0.0.0:8080"}`,
		`{"listen":"localhost:8080"}`,
		`{"listen":"127.0.0.1"}`,
	} {
		if _, err := ParseConfig([]byte(data)); err == nil {
			t.Errorf("ParseConfig(%s) succeeded", data)
		}
	}
}

func TestExampleConfigMatchesDefaults(t *testing.T) {
	cfg, err := LoadConfig("config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	if cfg != DefaultConfig() {
		t.Fatalf("config.example.json differs from the defaults: %+v", cfg)
	}
}

func TestLoadTestConfigOnlyRaisesPerIPLimits(t *testing.T) {
	cfg, err := LoadConfig("config.loadtest.json")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ConnectionsPerIP < 2000 || cfg.HandshakesPerIPPerMinute < 2000 {
		t.Fatalf("per-IP limits too low for 1,000 connections from one machine: %+v", cfg)
	}
	want := DefaultConfig()
	want.ConnectionsPerIP, want.HandshakesPerIPPerMinute = cfg.ConnectionsPerIP, cfg.HandshakesPerIPPerMinute
	if cfg != want {
		t.Fatalf("config.loadtest.json changes more than the per-IP limits: %+v", cfg)
	}
}
