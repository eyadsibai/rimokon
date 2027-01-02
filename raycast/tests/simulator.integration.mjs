import assert from "node:assert/strict";
import { spawn, execFileSync } from "node:child_process";
import { once } from "node:events";
import { copyFile, mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { isAbsolute, join } from "node:path";
import test from "node:test";
import { Worker } from "node:worker_threads";
import { RimokonClient } from "../src/rimokon.ts";
import { runtimeDirectory, withCleanup } from "./runtime.mjs";

// The extension's client with the real program and simulated devices. Run it only
// through run-simulator.sh in a sealed loopback namespace. The Go binaries in this
// folder are built from this checkout, and never from the live installation.
const bin = process.env.RIMOKON_RAYCAST_TEST_BIN;
assert.ok(bin && isAbsolute(bin), "Use run-simulator.sh to build the programs");
assert.equal(process.env.RIMOKON_NO_DISCOVERY, "1");
assert.equal(process.env.RIMOKON_TEST_OWN_NETWORK, "1");
const rimokon = join(bin, "rimokon");

// startSimulator gives the line that the simulator says once it listens, and a way
// to stop it, which the end of the test does too.
async function startSimulator(t, name, args) {
  const child = spawn(join(bin, name), args, {
    stdio: ["ignore", "pipe", "pipe"],
  });
  const stop = async () => {
    if (child.exitCode !== null || child.signalCode !== null) return;
    const exited = once(child, "exit");
    child.kill("SIGTERM");
    await exited;
  };
  t.after(stop);
  const ready = await new Promise((resolve, reject) => {
    const timer = setTimeout(
      () => reject(new Error(`${name} did not start`)),
      5000,
    );
    const failed = (error) => {
      clearTimeout(timer);
      reject(error);
    };
    child.once("error", failed);
    child.once("exit", () => failed(new Error(`${name} exited`)));
    child.stdout.once("data", (line) => {
      clearTimeout(timer);
      resolve(String(line));
    });
  });
  return { ready, stop };
}

// startTV is a simulated LG TV: state tells what it is at, and set changes it. LG
// wake needs a saved MAC even when no physical wake packet is sent, so settings has
// the synthetic address that the TV reports.
async function startTV(t, host) {
  await startSimulator(t, "lg-sim", ["--host", host, "--dlna"]);
  const ask = async (path, options) => {
    const response = await fetch(`http://${host}:1817/_sim/${path}`, {
      signal: AbortSignal.timeout(2000),
      ...options,
    });
    assert.equal(response.status, 200);
    return response.json();
  };
  const { mac } = await ask("state");
  assert.match(mac, /^(?:[0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$/);
  return {
    settings: `kind = 'lg'\nhost = '${host}'\nmac = '${mac}'\n`,
    state: () => ask("state"),
    set: (changes) =>
      ask("set", {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify(changes),
      }),
  };
}

// newHome has these settings and scenes, and nothing else of anyone's.
async function newHome(t, settings, scenes = {}) {
  const home = await mkdtemp(join(tmpdir(), "raycast-real-cli-"));
  t.after(() => rm(home, { recursive: true, force: true }));
  const runtime = await runtimeDirectory();
  t.after(() => rm(runtime, { recursive: true, force: true }));
  const env = {
    PATH: [
      bin,
      "/usr/bin",
      "/bin",
      "/usr/sbin",
      "/sbin",
      "/opt/homebrew/bin",
      "/usr/local/bin",
    ].join(":"),
    HOME: home,
    XDG_CONFIG_HOME: join(home, "config"),
    XDG_DATA_HOME: join(home, "data"),
    XDG_CACHE_HOME: join(home, "cache"),
    XDG_STATE_HOME: join(home, "state"),
    XDG_RUNTIME_DIR: runtime,
    RIMOKON_NO_DISCOVERY: "1",
    RIMOKON_TEST_NO_WOL: "1",
    RIMOKON_DLNA_PORT: "0",
    RIMOKON_CAST_HWENC: "off",
  };
  for (const [key, value] of Object.entries(env))
    if (key.startsWith("XDG_") && key !== "XDG_RUNTIME_DIR")
      await mkdir(value, { mode: 0o700 });
  const config = join(env.XDG_CONFIG_HOME, "rimokon");
  await mkdir(join(config, "scenes"), { recursive: true, mode: 0o700 });
  await writeFile(join(config, "config.toml"), settings, { mode: 0o600 });
  for (const [scene, lines] of Object.entries(scenes))
    await writeFile(join(config, "scenes", scene), lines, { mode: 0o600 });
  return { home, env, client: new RimokonClient(rimokon, env, 60_000) };
}

// until waits for what a simulated TV is to show.
async function until(seen, what) {
  const end = Date.now() + 10_000;
  while (!(await seen())) {
    assert.ok(Date.now() < end, what);
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

test(
  "Rimokon CLI contract works with two fake TVs, private file casting and an exact scene target",
  { timeout: 120_000 },
  async (t) => {
    const living = await startTV(t, "127.0.0.1");
    const bedroom = await startTV(t, "127.0.0.2");
    const { home, env, client } = await newHome(
      t,
      `default = 'living'\n[tv.living]\n${living.settings}[tv.bedroom]\n${bedroom.settings}`,
      { movie: "vol 27\n", evening: "vol 21\nstatus\nvol 22\n" },
    );
    assert.deepEqual(await client.tvs(), [
      { name: "living", kind: "lg", current: true },
      { name: "bedroom", kind: "lg", current: false },
    ]);
    assert.equal(await client.volume("living"), "12");
    await client.setVolume("bedroom", "37");
    assert.equal((await bedroom.state()).volume, 37);
    assert.equal((await living.state()).volume, 12);
    await assert.rejects(client.setVolume("bed", "80"), { exit: 2 });
    await assert.rejects(client.setVolume("bedroom", "-35 dB"), {
      message: "This TV counts from 0 to 100. It is at 37.",
    });
    assert.equal((await bedroom.state()).volume, 37);
    await client.mute("bedroom", true);
    assert.equal((await bedroom.state()).muted, true);
    await client.mute("bedroom", false);
    assert.equal((await bedroom.state()).muted, false);
    assert.deepEqual(await client.scenes(), ["evening", "movie"]);
    await client.runScene("bedroom", "movie");
    assert.equal((await bedroom.state()).volume, 27);
    assert.equal((await living.state()).volume, 12);

    // Raycast ends a command's thread some time after its window closes, here
    // while the TV is slow to answer the scene's second line.
    await bedroom.set({ foreground_delay: 1 });
    const command = new Worker(
      `const { workerData } = require("node:worker_threads");
      import(workerData.code).then(({ RimokonClient }) =>
        new RimokonClient(workerData.path, workerData.env)
          .runScene("bedroom", "evening"));`,
      {
        eval: true,
        workerData: {
          code: new URL("../src/rimokon.ts", import.meta.url).href,
          path: rimokon,
          env,
        },
      },
    );
    await until(
      async () => (await bedroom.state()).volume === 21,
      "the scene should begin",
    );
    await command.terminate();
    await until(
      async () => (await bedroom.state()).volume === 22,
      "the scene should go on to its last line",
    );
    assert.equal((await living.state()).volume, 12);
    await client.power("bedroom", true);
    assert.equal((await bedroom.state()).power, "Active");

    const file = join(home, "private movie; --all.mp4");
    execFileSync(
      "ffmpeg",
      [
        "-v",
        "error",
        "-f",
        "lavfi",
        "-i",
        "color=c=black:s=160x90:r=25",
        "-t",
        "1",
        "-c:v",
        "libx264",
        "-threads",
        "1",
        "-pix_fmt",
        "yuv420p",
        file,
      ],
      { env, timeout: 10_000, stdio: "ignore" },
    );
    await withCleanup(
      async () => {
        await client.cast("bedroom", [file]);
        await until(
          async () => (await bedroom.state()).dlna.actions.includes("Play"),
          "bedroom should receive the cast",
        );
        assert.ok(
          !(await living.state()).dlna.actions.includes("Play"),
          "living room must remain untouched",
        );
      },
      () =>
        execFileSync(rimokon, ["-t", "=bedroom", "cast", "quit"], {
          env,
          timeout: 10_000,
          stdio: "ignore",
        }),
      () => t.diagnostic("cast cleanup also failed"),
    );
    await client.power("bedroom", false);
    assert.notEqual((await bedroom.state()).power, "Active");
    assert.equal((await living.state()).power, "Active");
  },
);

test(
  "the volume of a TV with a receiver is the receiver's, in decibels",
  { timeout: 120_000 },
  async (t) => {
    const living = await startTV(t, "127.0.0.1");
    const receiver = await startSimulator(t, "denonavr-sim", []);
    const port = /:([0-9]+)\n$/.exec(receiver.ready)[1];
    const { client } = await newHome(
      t,
      `default = 'living'\n[tv.living]\n${living.settings}speaker = 'avr'\n` +
        `[speaker.avr]\nkind = 'denon-avr'\nhost = '127.0.0.1'\nport = ${port}\n`,
    );
    assert.equal(await client.volume("living"), "-34.5 dB");
    await assert.rejects(client.setVolume("living", "30"), {
      message:
        "The receiver counts in decibels. It is at -34.5 dB. Type a level like that.",
    });
    assert.equal(await client.volume("living"), "-34.5 dB");
    // every form that the extension sends is one that the program takes
    for (const [typed, level] of [
      ["-36 dB", "-36 dB"],
      ["−35,5 dB", "-35.5 dB"],
      ["0 dB", "0 dB"],
      ["+5.5 dB", "5.5 dB"],
      ["+18 dB", "18 dB"],
      ["-79.5 dB", "-79.5 dB"],
      ["min", "minimum"],
      ["-35 dB", "-35 dB"],
    ]) {
      await client.setVolume("living", typed);
      assert.equal(await client.volume("living"), level);
    }
    await client.stepVolume("living", "up");
    assert.equal(await client.volume("living"), "-34.5 dB");
    await client.stepVolume("living", "down");
    assert.equal(await client.volume("living"), "-35 dB");
    await client.mute("living", true);
    await client.mute("living", false);
    const { volume, muted } = await living.state();
    assert.deepEqual([volume, muted], [12, false]);

    await receiver.stop();
    await assert.rejects(client.setVolume("living", "-36 dB"), { exit: 1 });
    await assert.rejects(client.volume("living"), /may be off/);
  },
);

test(
  "a level that isn't reached is not said to be set, and a limit for the night holds",
  { timeout: 120_000 },
  async (t) => {
    const living = await startTV(t, "127.0.0.1");
    // An Android TV has to know this computer before it takes a command.
    const keys = await mkdtemp(join(tmpdir(), "raycast-keys-"));
    t.after(() => rm(keys, { recursive: true, force: true }));
    execFileSync(join(bin, "atv-sim"), ["--make-identity", keys]);
    const { ready } = await startSimulator(t, "atv-sim", [
      "--host",
      "127.0.0.2",
      "--paired",
      join(keys, "androidtv-cert.pem"),
    ]);
    const tv = JSON.parse(ready);
    const control = (changes) =>
      fetch(`http://${tv.host}:${tv.control_port}/_sim/set`, {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify(changes),
        signal: AbortSignal.timeout(2000),
      }).then((response) => assert.equal(response.status, 200));
    const most = (max) =>
      `quiet_hours = [{ from = "00:00", to = "12:00", max = ${max} }, ` +
      `{ from = "12:00", to = "00:00", max = ${max} }]\n`;
    const { client, env } = await newHome(
      t,
      `default = 'living'\n[tv.living]\n${living.settings}` +
        `[tv.shield]\nkind = 'androidtv'\nhost = '${tv.host}'\nmac = '${tv.mac}'\n` +
        `api_port = ${tv.api_port}\npair_port = ${tv.pair_port}\n` +
        `[volume_limits]\ntimezone = "UTC"\n[volume_limits.tv.living]\n${most(25)}`,
    );
    const saved = join(env.XDG_CONFIG_HOME, "rimokon", "keys");
    await mkdir(saved, { mode: 0o700 });
    for (const file of ["androidtv-cert.pem", "androidtv-key.pem"])
      await copyFile(join(keys, file), join(saved, file));

    await control({ volume: 10, max: 15 });
    assert.equal(await client.setVolume("shield", "12"), "12");
    assert.equal(await client.setVolume("shield", "50"), "15, not 50");
    assert.equal(await client.volume("shield"), "15");

    const held = { exit: 1, message: /volume limit is on/ };
    assert.equal(await client.setVolume("living", "24"), "24");
    await assert.rejects(client.setVolume("living", "30"), held);
    assert.equal(await client.volume("living"), "24");
    await client.stepVolume("living", "up");
    await assert.rejects(client.stepVolume("living", "up"), held);
    assert.equal((await living.state()).volume, 25);
    await client.stepVolume("living", "down");
    assert.equal((await living.state()).volume, 24);
  },
);
