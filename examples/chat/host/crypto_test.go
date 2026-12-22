package main

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"
)

type vectors struct {
	PairingKey      string `json:"pairing_key"`
	ChannelID       string `json:"channel_id"`
	HostToClientKey string `json:"host_to_client_key"`
	ClientToHostKey string `json:"client_to_host_key"`
	Frame           struct {
		Nonce, Sequence, Message, Frame string
	} `json:"frame"`
}

func readVectors(t *testing.T) (vectors, []byte) {
	t.Helper()
	data, err := os.ReadFile("../testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v, unhex(t, v.PairingKey)
}

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVectors(t *testing.T) {
	v, key := readVectors(t)
	k := hostKeys(key)
	if k.channel != v.ChannelID {
		t.Errorf("channel ID %s, want %s", k.channel, v.ChannelID)
	}
	if got := hex.EncodeToString(derive(key, infoHostToClient)); got != v.HostToClientKey {
		t.Errorf("host-to-client key %s", got)
	}
	if got := hex.EncodeToString(derive(key, infoClientToHost)); got != v.ClientToHostKey {
		t.Errorf("client-to-host key %s", got)
	}
	seq, _ := strconv.ParseUint(v.Frame.Sequence, 10, 64)
	frame := seal(k.send, unhex(t, v.Frame.Nonce), seq, v.Frame.Message)
	if got := hex.EncodeToString(frame); got != v.Frame.Frame {
		t.Errorf("frame %s", got)
	}
	// The browser receives with the host-to-client key: the host's send key.
	if gotSeq, msg, ok := receive(k.send, frame, 0); !ok || gotSeq != seq || msg != v.Frame.Message {
		t.Errorf("receive: %d %q %v", gotSeq, msg, ok)
	}
}

func TestReceiveRefuses(t *testing.T) {
	_, key := readVectors(t)
	k := hostKeys(key)
	browser := newAEAD(derive(key, infoClientToHost))
	frame := sealRandom(browser, 10, "hi")
	if seq, msg, ok := receive(k.recv, frame, 9); !ok || seq != 10 || msg != "hi" {
		t.Fatalf("receive: %d %q %v", seq, msg, ok)
	}
	for _, i := range []int{0, nonceSize, len(frame) - 1} {
		changed := append([]byte(nil), frame...)
		changed[i] ^= 1
		if _, _, ok := receive(k.recv, changed, 0); ok {
			t.Errorf("byte %d changed: accepted", i)
		}
	}
	for name, tt := range map[string]struct {
		frame []byte
		seen  uint64
		aead  bool
	}{
		"short":     {frame[:nonceSize+seqSize+tagSize-1], 0, true},
		"replayed":  {frame, 10, true},
		"older":     {frame, 11, true},
		"wrong key": {frame, 0, false},
	} {
		aead := k.recv
		if !tt.aead {
			aead = k.send
		}
		if _, _, ok := receive(aead, tt.frame, tt.seen); ok {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestNoncesAreRandom(t *testing.T) {
	_, key := readVectors(t)
	k := hostKeys(key)
	a, b := sealRandom(k.send, 1, "same"), sealRandom(k.send, 1, "same")
	if string(a[:nonceSize]) == string(b[:nonceSize]) {
		t.Fatal("same nonce twice")
	}
}

func TestNextSeq(t *testing.T) {
	now := time.UnixMicro(1000)
	for _, tt := range []struct{ last, want uint64 }{{0, 1000}, {1000, 1001}, {5000, 5001}} {
		if got := nextSeq(tt.last, now); got != tt.want {
			t.Errorf("nextSeq(%d) = %d, want %d", tt.last, got, tt.want)
		}
	}
}
