import assert from "node:assert/strict";
import { chmod, mkdir, symlink, writeFile } from "node:fs/promises";
import { join } from "node:path";
import test from "node:test";
import { Worker } from "node:worker_threads";
import {
  RimokonClient,
  RimokonError,
  addressVariables,
  binDirectories,
  findRimokon,
  selectedTV,
} from "../src/rimokon.ts";
import { TVs, fakeRimokon } from "./fake.mjs";

// What a shell may have picked for its own commands. Raycast can be started from one.
const elsewhere = [
  ...addressVariables,
  "RIMOKON_TV",
  "RIMOKON_TV_KIND",
  "RIMOKON_TV_HOST",
  "RIMOKON_SPEAKER",
  "RIMOKON_SONOS",
  "RIMOKON_SCENE_TV",
  "RIMOKON_SCENES",
  "RIMOKON_SELF",
  "BEAM_SPEAKER",
];

async function fakeClient(t, answers) {
  const fake = await fakeRimokon(t, answers);
  const env = {
    ...process.env,
    ...Object.fromEntries(elsewhere.map((name) => [name, "elsewhere"])),
    RIMOKON_NO_DISCOVERY: "1",
    BEAM_NO_DISCOVERY: "1",
  };
  return { ...fake, client: new RimokonClient(fake.path, env) };
}

test("find the program where its installers put it, or only at the path that is set", async (t) => {
  assert.deepEqual(binDirectories("/Users/me"), [
    "/Users/me/.local/bin",
    "/opt/homebrew/bin",
    "/usr/local/bin",
  ]);
  const fake = await fakeClient(t);
  const folders = ["one", "two", "three"].map((name) => join(fake.dir, name));
  for (const folder of folders) await mkdir(folder);
  await assert.rejects(findRimokon("", folders), /install Rimokon/i);
  // what can't be run is passed over: a folder, a dead link, a plain file
  await mkdir(join(folders[0], "rimokon"));
  await symlink(join(fake.dir, "gone"), join(folders[1], "rimokon"));
  await assert.rejects(findRimokon("", folders), /install Rimokon/i);
  const last = join(folders[2], "rimokon");
  await writeFile(last, "");
  await assert.rejects(findRimokon("", folders), /install Rimokon/i);
  await chmod(last, 0o755);
  assert.equal(await findRimokon("", folders), last);

  assert.equal(await findRimokon(fake.path, folders), fake.path);
  await assert.rejects(
    findRimokon(join(fake.dir, "missing"), folders),
    /could not be opened/i,
  );
  await assert.rejects(findRimokon("rimokon; say x", folders), /absolute path/);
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
    for (const name of elsewhere) assert.equal(c.env[name], undefined, name);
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

test("a failure says what to do, not what the program said, and nothing is tried again", async (t) => {
  const secret = { out: "secret scene text", err: "secret 192.0.2.7 /a/file" };
  const fake = await fakeClient(t, {
    "-t =bedroom mute": { code: 2, ...secret },
    "-t =living off": { code: 1, ...secret },
    "-t =living vol": { code: 1, ...secret },
    "-t =living movie": { code: 2, ...secret },
    "-t =living cast play --stdin": { code: 1, ...secret },
  });
  const file = join(fake.dir, "film.mp4");
  await writeFile(file, "a film");
  for (const [act, sentence, exit] of [
    [
      () => fake.client.mute("bedroom", true),
      "This TV can't do that, or it is no longer set up.",
      2,
    ],
    [
      () => fake.client.power("living", false),
      "The TV or its speaker did not do it.",
      1,
    ],
    [
      () => fake.client.volume("living"),
      "The TV or its speaker did not say its volume.",
      1,
    ],
    [
      () => fake.client.runScene("living", "movie"),
      "The scene did not finish.",
      2,
    ],
    [() => fake.client.cast("living", [file]), "The files were not cast.", 1],
  ])
    await assert.rejects(act, (error) => {
      assert.ok(error instanceof RimokonError);
      assert.equal(
        error.message,
        sentence + " Run rimokon logs in Terminal to see why.",
      );
      assert.equal(error.exit, exit);
      return true;
    });
  const told = (await fake.calls()).filter((c) => c.args[0] === "-t");
  assert.equal(told.length, 5);
});

test("a list that can't be read says which command shows why", async (t) => {
  const broken = { code: 1, err: "secret line of the settings" };
  const tvs = await fakeClient(t, { "tvs --json": broken });
  await assert.rejects(tvs.client.tvs(), /Run rimokon tvs in Terminal/);
  const scenes = await fakeClient(t, { scenes: broken });
  await assert.rejects(scenes.client.scenes(), /Run rimokon scenes in Term/);
  const old = await fakeClient(t, { "--complete help": broken });
  await assert.rejects(old.client.scenes(), /Update Rimokon/);
});

test("a program that doesn't end is stopped after two minutes, and not run again", async (t) => {
  const fake = await fakeClient(t, { "-t =living vol 30": { hold: true } });
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const held = fake.held();
  const slow = fake.client.volume("living", "30");
  const program = await held;
  t.mock.timers.tick(120_000);
  await assert.rejects(slow, /time.*out/i);
  await program.gone();
  assert.equal((await fake.calls()).length, 1);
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

test("a scene goes on when Raycast unloads the command", async (t) => {
  const fake = await fakeClient(t, {
    "-t =living movie": { hold: true, out: "vol 27\n", err: "one moment\n" },
  });
  const held = fake.held();
  // Raycast runs a command in a worker thread, and ends it some time after the
  // person closes the window.
  const command = new Worker(
    `const { workerData } = require("node:worker_threads");
    import(workerData.code).then(({ RimokonClient }) =>
      new RimokonClient(workerData.path).runScene("living", "movie"));`,
    {
      eval: true,
      workerData: {
        code: new URL("../src/rimokon.ts", import.meta.url).href,
        path: fake.path,
      },
    },
  );
  const scene = await held;
  await command.terminate();
  await scene.letGo();
});

test("LG and native volume readings, including muted, preserve the reported level", async (t) => {
  const fake = await fakeClient(t, {
    "-t =living vol": { out: "volume:  12 (muted)\n" },
    "-t =bedroom vol": { out: "?\n" },
  });
  assert.equal(await fake.client.volume("living"), "12 (muted)");
  await assert.rejects(fake.client.volume("bedroom"), /did not report/);
});
