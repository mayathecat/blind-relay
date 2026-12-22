// Pairing key, channel ID and encryption for the sample chat: no UI, no
// network. The host does the same in ../host/crypto.go; both check
// ../testdata/vectors.json. A classic script, so index.html works opened
// from disk; it also exports for Node, for chat.test.js.
"use strict";

const Chat = (() => {
  const subtle = globalThis.crypto.subtle;
  const utf8 = new TextEncoder();
  const fromUtf8 = new TextDecoder("utf-8", { fatal: true });

  const NONCE = 12, SEQ = 8, TAG = 16;
  const MAX_MESSAGE = 64 * 1024; // bytes of UTF-8: a frame stays far below the relay's 1 MiB

  function toB64url(bytes) {
    let s = "";
    for (const b of bytes) s += String.fromCharCode(b);
    return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }

  function fromB64url(text) {
    return Uint8Array.from(atob(text.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
  }

  // HKDF-SHA256 of the pairing key with an empty salt: 32 bytes.
  async function derive(pairingKey, info) {
    const ikm = await subtle.importKey("raw", pairingKey, "HKDF", false, ["deriveBits"]);
    const bits = await subtle.deriveBits(
      { name: "HKDF", hash: "SHA-256", salt: new Uint8Array(), info: utf8.encode(info) }, ikm, 256);
    return new Uint8Array(bits);
  }

  function aesKey(raw) {
    return subtle.importKey("raw", raw, "AES-GCM", false, ["encrypt", "decrypt"]);
  }

  // The client sends with the client-to-host key and receives with the other.
  async function clientKeys(pairingKey) {
    const [channel, send, recv] = await Promise.all([
      derive(pairingKey, "relay-channel-v1"), // as in the relay's spec
      derive(pairingKey, "chat-client-to-host-v1"),
      derive(pairingKey, "chat-host-to-client-v1"),
    ]);
    return { channel: toB64url(channel), send: await aesKey(send), recv: await aesKey(recv) };
  }

  // A frame: nonce, then AES-GCM of the sequence number (8 bytes, big-endian) and the message.
  async function seal(key, nonce, seq, message) {
    const text = utf8.encode(message);
    const plain = new Uint8Array(SEQ + text.length);
    new DataView(plain.buffer).setBigUint64(0, seq);
    plain.set(text, SEQ);
    const sealed = new Uint8Array(await subtle.encrypt({ name: "AES-GCM", iv: nonce }, key, plain));
    const frame = new Uint8Array(NONCE + sealed.length);
    frame.set(nonce);
    frame.set(sealed, NONCE);
    return frame;
  }

  // A random nonce, so a restarted peer never reuses one.
  function sealRandom(key, seq, message) {
    return seal(key, crypto.getRandomValues(new Uint8Array(NONCE)), seq, message);
  }

  // Opens a frame: null if it doesn't decrypt, or if its sequence number isn't
  // higher than seen, the highest so far (a replay).
  async function receive(key, frame, seen) {
    if (frame.length < NONCE + SEQ + TAG) return null;
    try {
      const plain = new Uint8Array(await subtle.decrypt(
        { name: "AES-GCM", iv: frame.subarray(0, NONCE) }, key, frame.subarray(NONCE)));
      const seq = new DataView(plain.buffer).getBigUint64(0);
      return seq > seen ? { seq, message: fromUtf8.decode(plain.subarray(SEQ)) } : null;
    } catch {
      return null;
    }
  }

  // The sequence number after last: the time in microseconds, so it keeps
  // rising across reloads, and always more than last.
  function nextSeq(last, nowMicros) {
    return last + 1n > nowMicros ? last + 1n : nowMicros;
  }

  function tooLong(message) {
    return utf8.encode(message).length > MAX_MESSAGE;
  }

  return { toB64url, fromB64url, derive, aesKey, clientKeys, seal, sealRandom, receive, nextSeq, tooLong };
})();

if (typeof module !== "undefined") module.exports = Chat;
