// Shared by the browser sender/receiver and the test runner.
const marker = [1, 0, 1, 0];
const checksum = id => (id ^ (id >>> 4) ^ (id >>> 8) ^ (id >>> 12)) & 15;

export function frameBits(id) {
  if (!Number.isInteger(id) || id < 1 || id > 65535) throw new Error('invalid frame ID');
  const word = (id << 4) | checksum(id);
  return [...marker, ...Array.from({ length: 20 }, (_, i) => (word >>> (19 - i)) & 1)];
}

export function frameID(bits) {
  if (bits.length !== 24 || marker.some((bit, i) => bits[i] !== bit) || bits.some(bit => bit !== 0 && bit !== 1)) return null;
  const word = bits.slice(4).reduce((number, bit) => (number << 1) | bit, 0);
  const id = word >>> 4;
  return id > 0 && checksum(id) === (word & 15) ? id : null;
}

export function summarizeDelays(samples) {
  if (!samples.length || samples.some(value => !Number.isFinite(value) || value < 0)) throw new Error('invalid delay samples');
  const sorted = [...samples].sort((a, b) => a - b);
  const rank = percentile => Number(sorted[Math.ceil(percentile * sorted.length) - 1].toFixed(1));
  return { count: sorted.length, medianMs: rank(0.5), p95Ms: rank(0.95), minMs: Number(sorted[0].toFixed(1)), maxMs: rank(1) };
}

export function validateResult(result, expectedAddress) {
  const { delays, video, audio, connection } = result;
  const loopback = address => expectedAddress ? address === expectedAddress : address === '127.0.0.1' || address === '::1';
  if (connection?.state !== 'connected' || !loopback(connection.localAddress) || !loopback(connection.remoteAddress)) {
    throw new Error('measurement did not use loopback peers');
  }
  if (!video?.mimeType?.startsWith('video/') || !(video.framesDecoded > 0) ||
      !(video.frameWidth > 0) || !(video.frameHeight > 0) || !audio?.mimeType?.startsWith('audio/') || !(audio.packetsReceived > 0)) {
    throw new Error('missing negotiated media');
  }
  if (!delays || !Number.isInteger(delays.count) || delays.count < 30 ||
      ![delays.minMs, delays.medianMs, delays.p95Ms, delays.maxMs].every(Number.isFinite) ||
      delays.count > video.framesDecoded || delays.minMs < 0 || delays.minMs > delays.medianMs || delays.medianMs > delays.p95Ms || delays.p95Ms > delays.maxMs) {
    throw new Error('insufficient delay measurement');
  }
}
