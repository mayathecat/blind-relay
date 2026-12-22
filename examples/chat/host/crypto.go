package main

// Pairing key, channel ID and encryption. The browser does the same in
// ../web/chat.js; both check ../testdata/vectors.json.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"time"
)

const (
	infoChannel      = "relay-channel-v1" // as in the relay's spec
	infoHostToClient = "chat-host-to-client-v1"
	infoClientToHost = "chat-client-to-host-v1"

	nonceSize  = 12
	seqSize    = 8
	tagSize    = 16
	maxMessage = 64 << 10 // bytes of UTF-8: a frame stays far below the relay's 1 MiB
)

// derive is HKDF-SHA256 of the pairing key with an empty salt: 32 bytes.
func derive(pairingKey []byte, info string) []byte {
	key, err := hkdf.Key(sha256.New, pairingKey, nil, info, 32)
	if err != nil {
		panic(err) // only for impossible lengths
	}
	return key
}

// keys are what a peer needs on the relay: the channel ID, and a key per direction.
type keys struct {
	channel    string
	send, recv cipher.AEAD
}

// hostKeys: the host sends with the host-to-client key and receives with the other.
func hostKeys(pairingKey []byte) keys {
	return keys{
		channel: base64.RawURLEncoding.EncodeToString(derive(pairingKey, infoChannel)),
		send:    newAEAD(derive(pairingKey, infoHostToClient)),
		recv:    newAEAD(derive(pairingKey, infoClientToHost)),
	}
}

func newAEAD(key []byte) cipher.AEAD {
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err) // only for a key that isn't 16, 24 or 32 bytes
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	return aead
}

// seal makes a frame: nonce, then AES-GCM of the sequence number (8 bytes,
// big-endian) and the message.
func seal(aead cipher.AEAD, nonce []byte, seq uint64, msg string) []byte {
	plain := append(binary.BigEndian.AppendUint64(nil, seq), msg...)
	return aead.Seal(append([]byte(nil), nonce...), nonce, plain, nil)
}

// sealRandom seals with a random nonce, so a restarted peer never reuses one.
func sealRandom(aead cipher.AEAD, seq uint64, msg string) []byte {
	nonce := make([]byte, nonceSize)
	rand.Read(nonce) // never fails
	return seal(aead, nonce, seq, msg)
}

// receive opens a frame. It's refused (ok false) if it doesn't decrypt, or
// if its sequence number isn't higher than seen, the highest so far: a replay.
func receive(aead cipher.AEAD, frame []byte, seen uint64) (seq uint64, msg string, ok bool) {
	if len(frame) < nonceSize+seqSize+tagSize {
		return 0, "", false
	}
	plain, err := aead.Open(nil, frame[:nonceSize], frame[nonceSize:], nil)
	if err != nil {
		return 0, "", false
	}
	seq = binary.BigEndian.Uint64(plain)
	if seq <= seen {
		return 0, "", false
	}
	return seq, string(plain[seqSize:]), true
}

// nextSeq is the sequence number after last: the time in microseconds, so it
// keeps rising across restarts, and always more than last.
func nextSeq(last uint64, now time.Time) uint64 {
	return max(last+1, uint64(now.UnixMicro()))
}
