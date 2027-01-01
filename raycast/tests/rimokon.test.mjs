import assert from "node:assert/strict";
import { mkdir, writeFile } from "node:fs/promises";
import { join } from "node:path";
import test from "node:test";
import { RimokonClient, findRimokon, selectedTV } from "../src/rimokon.ts";
import { TVs, fakeRimokon } from "./fake.mjs";

// A client of the stand-in program, in an environment where a shell picked
// another device for its own commands.
async function fakeClient(t, answers) {
  const fake = await fakeRimokon(t, answers);
  const env = {
    ...process.env,
    LGTV_HOST: "ambient",
    BEAM_SPEAKER: "ambient",
    RIMOKON_SPEAKER: "ambient",
    RIMOKON_TV: "ambient",
    RIMOKON_NO_DISCOVERY: "1",
    BEAM_NO_DISCOVERY: "1",
  };
  return { ...fake, client: new RimokonClient(fake.path, env) };
}

test("locate only the executable requested or a known installation", async (t) => {
  const fake = await fakeClient(t);
  assert.equal(await findRimokon(fake.path, fake.dir), fake.path);
  await assert.rejects(
    findRimokon("beam; echo unsafe", fake.dir),
    /absolute path/i,
  );
  await assert.rejects(
    findRimokon(join(fake.dir, "missing"), fake.dir),
    /executable/i,
  );
  const local = join(fake.dir, ".local", "bin");
  await mkdir(local, { recursive: true });
  const beam = join(local, "beam");
  await writeFile(beam, "#!/bin/sh\n", { mode: 0o700 });
  const rimokon = join(local, "rimokon");
  await writeFile(rimokon, "#!/bin/sh\n", { mode: 0o700 });
  assert.equal(await findRimokon(undefined, fake.dir), rimokon);
  assert.deepEqual(await fake.calls(), []);
});

test("list configured TVs without asking their status and choose exact saved selection", async (t) => {
  const fake = await fakeClient(t, {
    "tvs --json": {
      out: JSON.stringify(TVs.map((tv) => ({ ...tv, host: "sensitive" }))),
    },
  });
  assert.deepEqual(await fake.client.tvs(), TVs);
  assert.equal(selectedTV(TVs, "bedroom"), "bedroom");
  assert.equal(selectedTV(TVs), "living");
  assert.equal(selectedTV(TVs, "bed"), "");
  assert.equal(selectedTV([], "living"), "");
  assert.deepEqual(
    (await fake.calls()).map((c) => c.args),
    [["tvs", "--json"]],
  );
});

test("malformed or duplicate TV identities are rejected, empty means no setup", async (t) => {
  for (const out of [
    "broken",
    JSON.stringify([{ name: "-t", kind: "lg", current: true }]),
    JSON.stringify([TVs[0], TVs[0]]),
  ]) {
    const fake = await fakeClient(t, { "tvs --json": { out } });
    await assert.rejects(fake.client.tvs(), /TV list/i);
  }
  const empty = await fakeClient(t, { "tvs --json": { out: "[]" } });
  assert.deepEqual(await empty.client.tvs(), []);
});

test("power, volume, mute and unmute use exact selectors, ignore ambient addressing", async (t) => {
  const fake = await fakeClient(t, { "-t =living vol": { out: "42\n" } });
  await fake.client.power("bedroom", true);
  await fake.client.power("living", false);
  assert.equal(await fake.client.volume("living"), "42");
  await fake.client.volume("living", "37");
  await fake.client.volume("living", "up");
  await fake.client.volume("living", "down");
  await fake.client.mute("living", true);
  await fake.client.mute("living", false);
  const calls = await fake.calls();
  assert.deepEqual(
    calls.map((c) => c.args),
    [
      ["-t", "=bedroom", "on"],
      ["-t", "=living", "off"],
      ["-t", "=living", "vol"],
      ["-t", "=living", "vol", "37"],
      ["-t", "=living", "vol", "up"],
      ["-t", "=living", "vol", "down"],
      ["-t", "=living", "mute"],
      ["-t", "=living", "unmute"],
    ],
  );
  for (const c of calls) {
    assert.equal(c.env.LGTV_HOST, undefined);
    assert.equal(c.env.BEAM_SPEAKER, undefined);
    assert.equal(c.env.RIMOKON_SPEAKER, undefined);
    assert.equal(c.env.RIMOKON_TV, undefined);
    assert.equal(c.env.RIMOKON_NO_DISCOVERY, "1");
    assert.equal(c.env.BEAM_NO_DISCOVERY, "1");
    assert.equal(c.input, "");
    assert.equal(c.env.PATH.split(":")[0], fake.dir);
  }
});

test("invalid TV names and volume values do not invoke the CLI", async (t) => {
  const fake = await fakeClient(t);
  for (const tv of [
    undefined,
    null,
    123,
    "",
    "bed room",
    "--tv=evil",
    "../../x",
    "a\nb",
  ])
    await assert.rejects(fake.client.power(tv, true), /choose a TV/i);
  for (const value of ["101", "-1", "NaN", "5.5", "--help", "5;off", " 20"])
    await assert.rejects(fake.client.volume("living", value), /0.*100/i);
  assert.deepEqual(await fake.calls(), []);
});

test("cast passes actual file paths on stdin, rejects injection and missing files", async (t) => {
  const fake = await fakeClient(t);
  const file = join(fake.dir, "a private $movie; --all.mp4");
  await writeFile(file, "fixture");
  await fake.client.cast("bedroom", [file]);
  assert.deepEqual(
    (await fake.calls()).map((c) => [c.args, c.input]),
    [[["-t", "=bedroom", "cast", "play", "--stdin"], file + "\n"]],
  );
  for (const files of [
    [],
    ["relative.mp4"],
    [join(fake.dir, "bad\nname")],
    [join(fake.dir, "missing")],
    [fake.dir],
  ]) {
    await assert.rejects(fake.client.cast("bedroom", files), /file/i);
  }
  assert.equal((await fake.calls()).length, 1);
});

test("scene names are checked against the installed CLI's commands and rechecked before execution", async (t) => {
  const fake = await fakeClient(t, {
    scenes: {
      out: "movie\nnight\n--help\non\noff\ncustom-command\n../unsafe\n",
    },
    "--complete help": {
      out: "help\non\noff\nvol\ncast\ncustom-command\nall\nconfig\n",
    },
  });
  assert.deepEqual(await fake.client.scenes(), ["movie", "night"]);
  await fake.client.runScene("bedroom", "movie");
  for (const scene of [
    "off",
    "custom-command",
    "--help",
    "missing",
    "../unsafe",
  ])
    await assert.rejects(fake.client.runScene("living", scene), /scene/i);
  const actionCalls = (await fake.calls()).filter((c) => c.args[0] === "-t");
  assert.deepEqual(
    actionCalls.map((c) => c.args),
    [["-t", "=bedroom", "movie"]],
  );
});

test("ambiguous scene listing and incompatible help topic output fail closed", async (t) => {
  const warning = await fakeClient(t, {
    scenes: { out: "off\nmovie\n", err: "command clash" },
  });
  await assert.rejects(warning.client.scenes(), /scene/i);
  await assert.rejects(warning.client.runScene("living", "movie"), /scene/i);
  const incomplete = await fakeClient(t, {
    "--complete help": { out: "help\n" },
  });
  await assert.rejects(incomplete.client.scenes(), /command/i);
  assert.equal(
    (await warning.calls()).some((c) => c.args[0] === "-t"),
    false,
  );
});

test("a refusal and a timeout are failures, without a second try or the program's private words", async (t) => {
  const fake = await fakeClient(t, {
    "-t =bedroom on": { code: 2, err: "secret token/filename" },
    "-t =living off": { code: 78, err: "secret old config" },
    "-t =living vol 30": { hold: true },
  });
  await assert.rejects(
    fake.client.power("bedroom", true),
    (e) => /exit 2/.test(e.message) && !e.message.includes("secret"),
  );
  await assert.rejects(fake.client.power("living", false), /rimokon doctor/i);
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const held = fake.held();
  const slow = fake.client.volume("living", "30");
  const program = await held;
  t.mock.timers.tick(120_000);
  await assert.rejects(slow, /time.*out/i);
  await program.gone();
  assert.deepEqual(
    (await fake.calls()).map((c) => c.args),
    [
      ["-t", "=bedroom", "on"],
      ["-t", "=living", "off"],
      ["-t", "=living", "vol", "30"],
    ],
  );
});

test("a timeout stops a scene and what it started, so neither acts later", async (t) => {
  const fake = await fakeClient(t, { "-t =living movie": { hold: "child" } });
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const held = fake.held();
  const scene = fake.client.runScene("living", "movie");
  const child = await held;
  t.mock.timers.tick(120_000);
  await assert.rejects(scene, /time.*out/i);
  await child.gone();
  assert.equal(
    (await fake.calls()).filter((c) => c.args[0] === "-t").length,
    1,
  );
});

test("LG and native volume readings, including muted, preserve the reported level", async (t) => {
  const fake = await fakeClient(t, {
    "-t =living vol": { out: "volume:  12 (muted)\n" },
    "-t =bedroom vol": { out: "?\n" },
  });
  assert.equal(await fake.client.volume("living"), "12 (muted)");
  await assert.rejects(fake.client.volume("bedroom"), /did not report/);
});
