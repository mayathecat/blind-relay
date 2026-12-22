"use strict";
// node --test examples/chat/web/chat.test.js

const test = require("node:test");
const assert = require("node:assert/strict");
const Chat = require("./chat.js");
const v = require("../testdata/vectors.json");

const fromHex = (h) => Uint8Array.from(h.match(/../g), (b) => parseInt(b, 16));
const toHex = (b) => Buffer.from(b).toString("hex");
const pairingKey = fromHex(v.pairing_key);

test("channel ID and direction keys match the vectors", async () => {
  assert.equal(Chat.toB64url(await Chat.derive(pairingKey, "relay-channel-v1")), v.channel_id);
  assert.equal(toHex(await Chat.derive(pairingKey, "chat-host-to-client-v1")), v.host_to_client_key);
  assert.equal(toHex(await Chat.derive(pairingKey, "chat-client-to-host-v1")), v.client_to_host_key);
  assert.equal((await Chat.clientKeys(pairingKey)).channel, v.channel_id);
});

test("the frame matches the vector, and opens", async () => {
  const f = v.frame;
  const key = await Chat.aesKey(fromHex(v[f.key]));
  const frame = await Chat.seal(key, fromHex(f.nonce), BigInt(f.sequence), f.message);
  assert.equal(toHex(frame), f.frame);
  assert.deepEqual(await Chat.receive(key, fromHex(f.frame), 0n), { seq: BigInt(f.sequence), message: f.message });
});

test("the client receives what the host sends", async () => {
  const keys = await Chat.clientKeys(pairingKey);
  const hostSend = await Chat.aesKey(fromHex(v.host_to_client_key));
  const frame = await Chat.sealRandom(hostSend, 7n, "hi");
  assert.deepEqual(await Chat.receive(keys.recv, frame, 0n), { seq: 7n, message: "hi" });
  assert.equal(await Chat.receive(keys.send, frame, 0n), null, "the wrong direction's key opened it");
});

test("refuses changed, short, replayed and older frames", async () => {
  const key = await Chat.aesKey(fromHex(v.host_to_client_key));
  const frame = await Chat.sealRandom(key, 10n, "hi");
  for (const i of [0, 12, frame.length - 1]) {
    const changed = frame.slice();
    changed[i] ^= 1;
    assert.equal(await Chat.receive(key, changed, 0n), null, `byte ${i} changed`);
  }
  assert.equal(await Chat.receive(key, frame.subarray(0, 35), 0n), null, "short");
  assert.equal(await Chat.receive(key, frame, 10n), null, "replayed");
  assert.equal(await Chat.receive(key, frame, 11n), null, "older");
  assert.notEqual(await Chat.receive(key, frame, 9n), null);
});

test("nonces are random", async () => {
  const key = await Chat.aesKey(fromHex(v.host_to_client_key));
  const a = await Chat.sealRandom(key, 1n, "same"), b = await Chat.sealRandom(key, 1n, "same");
  assert.notEqual(toHex(a.subarray(0, 12)), toHex(b.subarray(0, 12)));
});

test("sequence numbers keep rising when the clock goes back", () => {
  assert.equal(Chat.nextSeq(0n, 1000n), 1000n);
  assert.equal(Chat.nextSeq(1000n, 500n), 1001n);
  assert.equal(Chat.nextSeq(1000n, 2000n), 2000n);
});

test("base64url and the message limit", () => {
  assert.deepEqual(Chat.fromB64url(Chat.toB64url(pairingKey)), pairingKey);
  assert.equal(Chat.toB64url(Uint8Array.of(0xfb, 0xff)), "-_8");
  assert.equal(Chat.tooLong("a".repeat(64 * 1024)), false);
  assert.equal(Chat.tooLong("a".repeat(64 * 1024 + 1)), true);
});
