import { frameBits, frameID, summarizeDelays } from './measure.mjs';

const parameters = new URLSearchParams(location.search);
const width = Number(parameters.get('width'));
const height = Number(parameters.get('height'));
const fps = Number(parameters.get('fps'));
const warmupMs = Number(parameters.get('warmupMs'));
const sampleMs = Number(parameters.get('sampleMs'));
const preferredCodec = parameters.get('codec');
const source = document.querySelector('#source');
const video = document.querySelector('#receiver');
const status = document.querySelector('#status');
const wait = ms => new Promise(resolve => setTimeout(resolve, ms));

async function until(condition, description, timeoutMs = 10000) {
  const end = performance.now() + timeoutMs;
  while (!condition()) {
    if (performance.now() >= end) throw new Error(`timed out: ${description}`);
    await wait(20);
  }
}

function mediaStats(report, direction, kind) {
  const stream = [...report.values()].find(s => s.type === direction && s.kind === kind);
  if (!stream) throw new Error(`missing ${direction} ${kind}`);
  const codec = report.get(stream.codecId);
  return {
    mimeType: codec?.mimeType,
    clockRate: codec?.clockRate,
    sdpFmtpLine: codec?.sdpFmtpLine,
    frameWidth: stream.frameWidth,
    frameHeight: stream.frameHeight,
    framesPerSecond: stream.framesPerSecond,
    framesDecoded: stream.framesDecoded,
    framesDropped: stream.framesDropped,
    framesEncoded: stream.framesEncoded,
    packetsReceived: stream.packetsReceived,
    packetsLost: stream.packetsLost,
    bytesReceived: stream.bytesReceived,
    bytesSent: stream.bytesSent,
    jitterMs: stream.jitter === undefined ? undefined : Number((stream.jitter * 1000).toFixed(1)),
    jitterBufferMs: stream.jitterBufferEmittedCount ?
      Number((1000 * stream.jitterBufferDelay / stream.jitterBufferEmittedCount).toFixed(1)) : undefined,
    encoder: stream.encoderImplementation,
    decoder: stream.decoderImplementation,
    qualityLimitationReason: stream.qualityLimitationReason,
  };
}

async function measure() {
  source.width = width;
  source.height = height;
  const ctx = source.getContext('2d', { alpha: false });
  const strip = document.createElement('canvas');
  strip.width = 24;
  strip.height = 1;
  const read = strip.getContext('2d', { willReadFrequently: true });
  read.imageSmoothingEnabled = false;
  const generated = new Map();
  const delays = [];
  let id = 0, lastReceived = 0, unreadable = 0, sampled = 0, sampleStart = Infinity;
  let done = false, frameCallback, timer;

  const videoStream = source.captureStream(0);
  const track = videoStream.getVideoTracks()[0];
  track.contentHint = 'detail';
  const audioContext = new AudioContext({ sampleRate: 48000, sinkId: { type: 'none' } });
  const audioDestination = audioContext.createMediaStreamDestination();
  const oscillator = audioContext.createOscillator();
  const gain = audioContext.createGain();
  gain.gain.value = 0.05;
  oscillator.frequency.value = 440;
  oscillator.connect(gain).connect(audioDestination);
  oscillator.start();
  const stun = parameters.get('stun');
  const iceServers = stun ? [{ urls: stun }] : [];
  const sender = new RTCPeerConnection({ iceServers, bundlePolicy: 'max-bundle' });
  const receiver = new RTCPeerConnection({ iceServers, bundlePolicy: 'max-bundle' });
  const incoming = new MediaStream();
  video.srcObject = incoming;
  receiver.ontrack = event => incoming.addTrack(event.track);

  function paint() {
    id += 1;
    generated.set(id, performance.now());
    generated.delete(id - 2048);
    ctx.fillStyle = '#171f2f';
    ctx.fillRect(0, 0, width, height);
    // Moving bars exercise motion while the text resembles
    // a small desktop widget. This never captures a real screen.
    for (let i = 0; i < 40; i++) {
      ctx.fillStyle = `hsl(${(i * 23 + id * 2) % 360} 70% 45%)`;
      const x = ((i * width / 20 + id * 9) % width);
      const y = height * (0.12 + (i % 9) * 0.087);
      ctx.fillRect(x, y, width * 0.16, height * 0.065);
    }
    ctx.fillStyle = 'white';
    ctx.font = `${Math.round(height * 0.07)}px monospace`;
    ctx.fillText(`Synthetic frame ${id}`, width * 0.03, height * 0.95);
    // The marker spans the source width, so resolution adaptation preserves it.
    for (const [i, bit] of frameBits(id).entries()) {
      const start = Math.floor(width * i / 24);
      ctx.fillStyle = bit ? '#fff' : '#000';
      ctx.fillRect(start, 0, Math.ceil(width * (i + 1) / 24) - start, Math.ceil(height * 0.08));
    }
    track.requestFrame();
  }

  function receive() {
    if (done) return;
    if (video.videoWidth && video.videoHeight) {
      // Sample one row inside the marker. No readback of the full frame.
      read.drawImage(video, 0, Math.floor(video.videoHeight * 0.04), video.videoWidth, 1, 0, 0, 24, 1);
      const data = read.getImageData(0, 0, 24, 1).data;
      const current = frameID(Array.from({ length: 24 }, (_, i) => data[4 * i] > 128 ? 1 : 0));
      const now = performance.now();
      if (now >= sampleStart) {
        sampled++;
        if (current === null || !generated.has(current)) unreadable++;
        else if (current > lastReceived && generated.get(current) >= sampleStart) delays.push(now - generated.get(current));
      }
      if (current !== null && generated.has(current)) lastReceived = Math.max(current, lastReceived);
    }
    frameCallback = video.requestVideoFrameCallback(receive);
  }

  try {
    const transceiver = sender.addTransceiver(track, { direction: 'sendonly', streams: [videoStream] });
    if (preferredCodec === 'h264') {
      const codecs = RTCRtpSender.getCapabilities('video').codecs;
      const h264 = codecs.filter(codec => codec.mimeType.toLowerCase() === 'video/h264');
      if (!h264.length) throw new Error('H.264 not available in browser');
      transceiver.setCodecPreferences([...h264, ...codecs.filter(codec => !h264.includes(codec))]);
    }
    sender.addTrack(audioDestination.stream.getAudioTracks()[0], audioDestination.stream);
    await audioContext.resume();
    paint();
    timer = setInterval(paint, 1000 / fps);
    frameCallback = video.requestVideoFrameCallback(receive);
    const setupStart = performance.now();
    // The offer and answer stay in this page. No external STUN, TURN or signalling service.
    await sender.setLocalDescription(await sender.createOffer());
    await until(() => sender.iceGatheringState === 'complete', 'sender ICE');
    await receiver.setRemoteDescription(sender.localDescription);
    await receiver.setLocalDescription(await receiver.createAnswer());
    await until(() => receiver.iceGatheringState === 'complete', 'receiver ICE');
    await sender.setRemoteDescription(receiver.localDescription);
    try {
      await until(() => receiver.connectionState === 'connected' && lastReceived > 0, 'first decoded frame');
    } catch (error) {
      const received = [...(await receiver.getStats()).values()].find(s => s.type === 'inbound-rtp' && s.kind === 'video');
      const sent = [...(await sender.getStats()).values()].find(s => s.type === 'outbound-rtp' && s.kind === 'video');
      const candidates = peer => (peer.localDescription?.sdp.match(/^a=candidate:/gm) || []).length;
      throw new Error(`${error.message}; sender ${sender.connectionState}/${sender.iceConnectionState} candidates=${candidates(sender)}, receiver ${receiver.connectionState}/${receiver.iceConnectionState} candidates=${candidates(receiver)}, video ${video.videoWidth}x${video.videoHeight} paused=${video.paused}, encoded=${sent?.framesEncoded}, decoded=${received?.framesDecoded}, id=${lastReceived}`);
    }
    const firstFrameMs = Number((performance.now() - setupStart).toFixed(1));
    status.textContent = 'Receiving synthetic frames';
    await wait(warmupMs);
    const generatedStart = id;
    sampleStart = performance.now();
    await wait(sampleMs);
    const elapsedMs = performance.now() - sampleStart;
    const generatedCount = id - generatedStart;
    done = true;
    clearInterval(timer);
    const receivedStats = await receiver.getStats();
    const sentStats = await sender.getStats();
    const transport = [...receivedStats.values()].find(s => s.type === 'transport' && s.selectedCandidatePairId);
    const pair = receivedStats.get(transport?.selectedCandidatePairId);
    const local = receivedStats.get(pair?.localCandidateId);
    const remote = receivedStats.get(pair?.remoteCandidateId);
    const incomingVideo = mediaStats(receivedStats, 'inbound-rtp', 'video');
    const outgoingVideo = mediaStats(sentStats, 'outbound-rtp', 'video');
    return {
      requested: { width, height, fps, preferredCodec },
      browser: navigator.userAgent.match(/(?:Chrome|Chromium)\/[\d.]+/)?.[0],
      firstFrameMs,
      elapsedMs: Number(elapsedMs.toFixed(1)),
      generatedCount, sampled, unreadable,
      generatedFPS: Number((generatedCount * 1000 / elapsedMs).toFixed(1)),
      receivedFPS: Number((delays.length * 1000 / elapsedMs).toFixed(1)),
      delays: summarizeDelays(delays),
      video: { ...incomingVideo, frameWidth: video.videoWidth, frameHeight: video.videoHeight, encoder: outgoingVideo.encoder,
        qualityLimitationReason: outgoingVideo.qualityLimitationReason },
      audio: mediaStats(receivedStats, 'inbound-rtp', 'audio'),
      connection: { state: receiver.connectionState, localAddress: local?.address, remoteAddress: remote?.address,
        localKind: local?.candidateType, remoteKind: remote?.candidateType, protocol: local?.protocol,
        roundTripMs: pair?.currentRoundTripTime === undefined ? undefined : Number((pair.currentRoundTripTime * 1000).toFixed(1)) },
    };
  } finally {
    done = true;
    clearInterval(timer);
    if (frameCallback !== undefined) video.cancelVideoFrameCallback(frameCallback);
    sender.close();
    receiver.close();
    track.stop();
    audioDestination.stream.getTracks().forEach(track => track.stop());
    oscillator.stop();
    await audioContext.close();
  }
}

let result;
try { result = await measure(); }
catch (error) { result = { error: String(error.message || error) }; }
status.textContent = result.error || 'Measurement complete';
await fetch('/result', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(result) });
