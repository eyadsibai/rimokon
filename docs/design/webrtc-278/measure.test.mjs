import test from 'node:test';
import assert from 'node:assert/strict';
import { frameBits, frameID, summarizeDelays, validateResult } from './measure.mjs';

test('frame IDs survive the pixel encoding and reject corrupted markers', () => {
  for (const id of [1, 19, 255, 65535]) assert.equal(frameID(frameBits(id)), id);
  const corrupted = frameBits(42);
  corrupted[0] ^= 1;
  assert.equal(frameID(corrupted), null);
  const badChecksum = frameBits(42);
  badChecksum[badChecksum.length - 1] ^= 1;
  assert.equal(frameID(badChecksum), null);
});

test('summary uses sorted nearest rank and retains all valid samples', () => {
  assert.deepEqual(summarizeDelays([39, 10, 70, 20, 30]), {
    count: 5, medianMs: 30, p95Ms: 70, minMs: 10, maxMs: 70,
  });
  assert.throws(() => summarizeDelays([]), /samples/i);
  assert.throws(() => summarizeDelays([10, -1]), /samples/i);
});

const successful = {
  delays: { count: 180, medianMs: 80, p95Ms: 105, minMs: 55, maxMs: 160 },
  video: { mimeType: 'video/VP8', framesDecoded: 210, frameWidth: 1920, frameHeight: 1080 },
  audio: { mimeType: 'audio/opus', packetsReceived: 230 },
  connection: { state: 'connected', localAddress: '127.0.0.1', remoteAddress: '127.0.0.1', protocol: 'udp' },
};

test('a successful report proves a video stream, audio RTP and loopback peers', () => {
  assert.doesNotThrow(() => validateResult(successful));
  for (const bad of [
    { ...successful, delays: { ...successful.delays, count: 0 } },
    { ...successful, video: { ...successful.video, framesDecoded: 0 } },
    { ...successful, audio: { ...successful.audio, packetsReceived: 0 } },
    { ...successful, connection: { ...successful.connection, remoteAddress: '192.0.2.1' } },
    { ...successful, connection: { ...successful.connection, state: 'failed' } },
  ]) assert.throws(() => validateResult(bad), /measurement|loopback|media/i);
});

test('the isolated lab uses only its exact explicitly selected host address', () => {
  const synthetic = { ...successful, connection: { ...successful.connection,
    localAddress: '192.0.2.1', remoteAddress: '192.0.2.1' } };
  assert.doesNotThrow(() => validateResult(synthetic, '192.0.2.1'));
  assert.throws(() => validateResult(synthetic), /loopback/i);
  assert.throws(() => validateResult({ ...synthetic, connection: { ...synthetic.connection, remoteAddress: '192.0.2.2' } }, '192.0.2.1'), /loopback/i);
  assert.throws(() => validateResult({ ...synthetic, delays: { ...synthetic.delays, count: 0 },
    connection: { ...synthetic.connection, remoteAddress: '192.0.2.2' } }, '192.0.2.1'), /loopback/i);
});
