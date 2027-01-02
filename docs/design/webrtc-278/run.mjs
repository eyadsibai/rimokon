import { createServer } from 'node:http';
import { createSocket } from 'node:dgram';
import { readFile, mkdtemp, rm, open } from 'node:fs/promises';
import { spawn } from 'node:child_process';
import { networkInterfaces, tmpdir } from 'node:os';
import { join } from 'node:path';
import { validateResult } from './measure.mjs';
import { bindingResponse } from './stun.mjs';

// Chrome's own network has one address besides loopback's, and no way out. Nothing else may be there.
const labAddress = process.env.RIMOKON_WEBRTC_ADDRESS || undefined;
const scratch = process.env.RIMOKON_WEBRTC_SCRATCH;
const scratchDirectories = { HOME: 'home', XDG_CONFIG_HOME: 'config', XDG_DATA_HOME: 'data', XDG_STATE_HOME: 'state',
  XDG_CACHE_HOME: 'cache', XDG_RUNTIME_DIR: 'runtime', TMPDIR: 'tmp' };
const outside = Object.values(networkInterfaces()).flat().filter(address => !address.internal).map(address => address.address);
if (!scratch || Object.entries(scratchDirectories).some(([key, subdir]) => process.env[key] !== join(scratch, subdir)) ||
    outside.join() !== (labAddress ?? '')) {
  throw new Error('Start it with run.sh, which gives it a network, a home and a browser profile of its own');
}
const options = new Set(process.argv.slice(2));
if ([...options].some(option => !['--smoke', '--repeat', '--high-fps'].includes(option)) ||
    (options.has('--smoke') && options.has('--high-fps'))) {
  throw new Error('usage: run.sh [--pure-loopback] [--smoke | --high-fps] [--repeat]');
}
const smoke = options.has('--smoke');
const repeat = options.has('--repeat') ? 3 : 1;
let profiles;
if (smoke) profiles = [[640, 360, 30, 'default']];
else if (options.has('--high-fps')) profiles = [[1920, 1080, 60, 'default'], [1920, 1080, 60, 'h264']];
else profiles = [[1280, 720, 30, 'default'], [1920, 1080, 30, 'default'], [1920, 1080, 30, 'h264']];
const assets = new Map();
for (const [route, file, type] of [
  ['/', 'page.html', 'text/html'], ['/page.mjs', 'page.mjs', 'text/javascript'], ['/measure.mjs', 'measure.mjs', 'text/javascript'],
]) assets.set(route, { data: await readFile(new URL(file, import.meta.url)), type });

async function run(profile) {
  const [width, height, fps, codec] = profile;
  const directory = await mkdtemp(join(tmpdir(), 'webrtc-'));
  const log = await open(join(directory, 'chrome.log'), 'w');
  let report, rejectReport;
  const result = new Promise((resolve, reject) => { report = resolve; rejectReport = reject; });
  const stun = labAddress ? createSocket('udp4') : null;
  let stunRequests = 0;
  if (stun) stun.on('message', (message, source) => {
    if (source.address !== labAddress) return;
    const answer = bindingResponse(message, source.address, source.port);
    if (answer) {
      stunRequests++;
      stun.send(answer, source.port, source.address);
    }
  });
  const server = createServer(async (request, response) => {
    const path = request.url.split('?', 1)[0];
    const asset = assets.get(path);
    if (request.method === 'GET' && asset) {
      response.writeHead(200, { 'Content-Type': asset.type, 'Cache-Control': 'no-store' }).end(asset.data);
    } else if (request.method === 'POST' && path === '/result') {
      try {
        const chunks = [];
        let size = 0;
        for await (const chunk of request) {
          size += chunk.length;
          if (size > 16384) throw new Error('oversize report');
          chunks.push(chunk);
        }
        const value = JSON.parse(Buffer.concat(chunks).toString('utf8'));
        response.writeHead(204).end();
        report(value);
      } catch (error) {
        response.writeHead(400).end();
        rejectReport(error);
      }
    } else response.writeHead(404).end();
  });
  let browser, exited, timer;
  try {
    await new Promise((resolve, reject) => { server.once('error', reject); server.listen(0, '127.0.0.1', resolve); });
    const query = new URLSearchParams({ width, height, fps, codec, warmupMs: smoke ? 1000 : 2000, sampleMs: smoke ? 2500 : 6000 });
    if (stun) {
      await new Promise((resolve, reject) => { stun.once('error', reject); stun.bind(0, labAddress, resolve); });
      stun.on('error', rejectReport);
      query.set('stun', `stun:${labAddress}:${stun.address().port}`);
    }
    const url = `http://127.0.0.1:${server.address().port}/?${query}`;
    const executable = process.env.CHROME;
    browser = spawn(executable, [
      '--headless=new', '--no-sandbox', // Only inside the sealed user/network namespace, on locally generated content.
      '--disable-gpu', '--disable-dev-shm-usage', '--mute-audio', '--disable-audio-output', '--no-first-run', '--no-default-browser-check',
      '--disable-background-networking', '--disable-component-update', '--disable-sync', '--disable-extensions',
      '--disable-features=WebRtcHideLocalIpsWithMdns,MediaRouter', '--allow-loopback-in-peer-connection',
      '--webrtc-ip-handling-policy=default',
      '--autoplay-policy=no-user-gesture-required', '--disable-background-timer-throttling', '--window-size=1280,720',
      `--user-data-dir=${join(directory, 'profile')}`, url,
    ], { detached: true, stdio: ['ignore', 'ignore', log.fd] });
    exited = new Promise(resolve => { browser.once('close', resolve); });
    browser.once('error', rejectReport);
    browser.once('exit', code => rejectReport(new Error(`browser exited (${code}) before measurement`)));
    timer = setTimeout(() => rejectReport(new Error('measurement timed out')), 45000);
    const value = await result;
    if (!value || typeof value !== 'object') throw new Error('invalid browser measurement');
    if (value.error) throw new Error(`${value.error}; local STUN requests=${stunRequests}`);
    if (value.requested?.width !== width || value.requested.height !== height || value.requested.fps !== fps || value.requested.preferredCodec !== codec) {
      throw new Error('measurement requested profile mismatch');
    }
    try { validateResult(value, labAddress); }
    catch (error) {
      // Retain the diagnostic for a stream that could not supply enough valid
      // samples. The caller still gets a failing exit code and no certified percentile.
      if (error.message !== 'insufficient delay measurement') throw error;
      return { ...value, delays: { count: value.delays?.count ?? 0 }, stunRequests, measurementError: error.message };
    }
    return { ...value, stunRequests };
  } catch (error) {
    const diagnostic = await readFile(join(directory, 'chrome.log'), 'utf8');
    if (diagnostic) process.stderr.write(diagnostic.split('\n').slice(-8).join('\n') + '\n');
    throw error;
  } finally {
    clearTimeout(timer);
    if (browser?.pid && browser.exitCode === null && browser.signalCode === null) {
      // Chrome's children are in the group created by this invocation.
      try { process.kill(-browser.pid, 'SIGTERM'); } catch (error) { if (error.code !== 'ESRCH') throw error; }
      await Promise.race([exited, new Promise(resolve => setTimeout(resolve, 2000))]);
      if (browser.exitCode === null && browser.signalCode === null) {
        try { process.kill(-browser.pid, 'SIGKILL'); } catch (error) { if (error.code !== 'ESRCH') throw error; }
        await exited;
      }
    }
    server.closeAllConnections();
    await new Promise(resolve => server.close(resolve));
    if (stun) { try { stun.close(); } catch (error) { if (error.code !== 'ERR_SOCKET_DGRAM_NOT_RUNNING') throw error; } }
    await log.close();
    await rm(directory, { recursive: true, force: true });
  }
}

for (const profile of profiles) for (let sample = 1; sample <= repeat; sample++) {
  const measurement = await run(profile);
  console.log(JSON.stringify({ sample, ...measurement }));
  if (measurement.measurementError) process.exitCode = 1;
}
