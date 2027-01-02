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
];

async function fakeClient(t, answers) {
  const fake = await fakeRimokon(t, answers);
  const env = {
    ...process.env,
    ...Object.fromEntries(elsewhere.map((name) => [name, "elsewhere"])),
    RIMOKON_NO_DISCOVERY: "1",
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
  await assert.rejects(findRimokon("rimokon; say x", folders), /full path/);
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
  // without a default, only a TV that is the only one is picked by itself
  const none = TVs.map((tv) => ({ ...tv, current: false }));
  assert.equal(selectedTV(none), "");
  assert.equal(selectedTV(none.slice(1)), "bedroom");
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
  await fake.client.setVolume("living", "37");
  await fake.client.stepVolume("living", "up");
  await fake.client.stepVolume("living", "down");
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
    assert.equal(c.input, "");
    assert.equal(c.env.PATH.split(":")[0], fake.dir);
  }
});

// A Mac app's PATH has none of Homebrew's folders, where FFmpeg is.
test("the program finds its tools where they are installed, and not in a relative folder", async (t) => {
  const fake = await fakeRimokon(t);
  const env = { HOME: "/Users/me", PATH: "tools::/opt/tools:/usr/bin" };
  await new RimokonClient(fake.path, env).power("living", false);
  const [call] = await fake.calls();
  assert.deepEqual(call.env.PATH.split(":"), [
    fake.dir,
    "/Users/me/.local/bin",
    "/opt/homebrew/bin",
    "/usr/local/bin",
    "/opt/tools",
    "/usr/bin",
    "/bin",
    "/usr/sbin",
    "/sbin",
  ]);
});

test("invalid TV names do not invoke the CLI", async (t) => {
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
  assert.deepEqual(await fake.calls(), []);
});

test("cast passes actual file paths on stdin, rejects injection and missing files", async (t) => {
  const fake = await fakeClient(t);
  const file = join(fake.dir, "a private $movie; --all.mp4");
  await writeFile(file, "fixture");
  // on stdin, its name would be two files
  const two = join(fake.dir, "one\ntwo.mp4");
  await writeFile(two, "fixture");
  await fake.client.cast("bedroom", [file]);
  assert.deepEqual(
    (await fake.calls()).map((c) => [c.args, c.input]),
    [[["-t", "=bedroom", "cast", "play", "--stdin"], file + "\n"]],
  );
  for (const [files, advice] of [
    [[], /choose a file/i],
    [["relative.mp4"], /file/i],
    [[two], /line break/],
    [[join(fake.dir, "missing")], /missing/],
    [[file, fake.dir], /regular file/],
  ])
    await assert.rejects(fake.client.cast("bedroom", files), advice);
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

test("a scene's name can have the letters of any script", async (t) => {
  // (the third has its accents apart, as some Mac programs write them)
  const names = ["فيلم_2", "Été", "E\u0301te\u0301", "映画"];
  const others = ["-فيلم", "فيلم ليلي", "a.b", "\u202efilm", "\u0301a"];
  const fake = await fakeClient(t, {
    scenes: { out: [...names, ...others, ""].join("\n") },
  });
  assert.deepEqual(await fake.client.scenes(), names);
  for (const name of names) await fake.client.runScene("living", name);
  for (const name of others)
    await assert.rejects(fake.client.runScene("living", name), /scene/i);
  assert.deepEqual(
    (await fake.calls())
      .filter((c) => c.args[0] === "-t")
      .map((c) => c.args.at(-1)),
    names,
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
    "-t =bedroom on": { code: 2, ...secret },
    "-t =bedroom vol": { code: 2, ...secret },
    "-t =bedroom cast play --stdin": { code: 2, ...secret },
    "-t =living on": { code: 1, ...secret },
    "-t =living off": { code: 1, ...secret },
    "-t =living vol": { code: 1, ...secret },
    "-t =living vol 30": { code: 1, ...secret },
    "-t =living vol up": { code: 1, ...secret },
    "-t =living vol down": { code: 1, ...secret },
    "-t =living mute": { code: 1, ...secret },
    "-t =living unmute": { code: 1, ...secret },
    "-t =living movie": { code: 2, ...secret },
    "-t =living night": { code: 1, ...secret },
    "-t =living cast play --stdin": { code: 1, ...secret },
  });
  const file = join(fake.dir, "film.mp4");
  await writeFile(file, "a film");
  const { client } = fake;
  const cant = "The TV can't do that, or isn't set up any more. ";
  const held = "It may be off, or a volume limit is on. ";
  const acts = [
    [() => client.mute("bedroom", true), cant, 2],
    [() => client.power("bedroom", true), cant, 2],
    [() => client.volume("bedroom"), cant, 2],
    [() => client.cast("bedroom", [file]), cant, 2],
    // that a TV which doesn't turn on may be off is no news
    [() => client.power("living", true), "", 1],
    [() => client.power("living", false), "It may be off. ", 1],
    [() => client.volume("living"), "It may be off. ", 1],
    // what makes it louder, the person's own limit for the night can refuse
    [() => client.setVolume("living", "30"), held, 1],
    [() => client.stepVolume("living", "up"), held, 1],
    [() => client.mute("living", false), held, 1],
    [() => client.stepVolume("living", "down"), "It may be off. ", 1],
    [() => client.mute("living", true), "It may be off. ", 1],
    // (a mistake in a scene is exit 2 too)
    [() => client.runScene("living", "movie"), "It did not finish. ", 2],
    [() => client.runScene("living", "night"), "It did not finish. ", 1],
    [() => client.cast("living", [file]), "", 1],
  ];
  for (const [act, sentence, exit] of acts)
    await assert.rejects(act, (error) => {
      assert.ok(error instanceof RimokonError);
      assert.equal(
        error.message,
        sentence + "Run rimokon logs in Terminal to see why.",
      );
      assert.equal(error.exit, exit);
      return true;
    });
  const told = (await fake.calls()).filter((c) => c.args[0] === "-t");
  assert.equal(told.length, acts.length);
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
  for (const hold of [true, "deaf"]) {
    const fake = await fakeClient(t, { "-t =living vol 30": { hold } });
    t.mock.timers.enable({ apis: ["setTimeout"] });
    const held = fake.held();
    const slow = fake.client.setVolume("living", "30");
    const says = assert.rejects(slow, /time.*out/i);
    const program = await held;
    t.mock.timers.tick(120_000);
    // one that goes on when it's asked to stop is killed half a second later
    if (hold === "deaf") t.mock.timers.tick(500);
    await program.gone();
    await says;
    assert.equal((await fake.calls()).length, 1);
    t.mock.timers.reset();
  }
});

test("a program that is killed, says far too much or can't run gives no answer", async (t) => {
  for (const [answer, message] of [
    [{ out: "42\n", dies: true }, /stopped unexpectedly/],
    [{ out: "4".repeat(2 ** 20 + 1) }, /too much output/],
  ]) {
    const fake = await fakeClient(t, { "-t =living vol": answer });
    await assert.rejects(fake.client.volume("living"), message);
  }
  const gone = new RimokonClient("/no/such/rimokon");
  await assert.rejects(gone.volume("living"), /could not run/);
});

test("a timeout stops a scene and what it started, so neither acts later", async (t) => {
  const fake = await fakeClient(t, { "-t =living movie": { hold: "child" } });
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const held = fake.held();
  const scene = fake.client.runScene("living", "movie");
  const says = assert.rejects(scene, /time.*out/i);
  const child = await held;
  t.mock.timers.tick(120_000);
  await child.gone();
  await says;
  assert.equal(
    (await fake.calls()).filter((c) => c.args[0] === "-t").length,
    1,
  );
});

test("what was started goes on when Raycast unloads the command", async (t) => {
  for (const [told, answer, act, ...words] of [
    [
      "-t =living movie",
      { out: "vol 27\n", err: "one moment\n" },
      "runScene",
      "living",
      "movie",
    ],
    // (the level itself is the last thing that the program prints)
    ["-t =living vol 27", { err: "one moment\n" }, "setVolume", "living", "27"],
  ]) {
    const fake = await fakeClient(t, { [told]: { hold: true, ...answer } });
    const held = fake.held();
    // Raycast runs a command in a worker thread, and ends it some time after the
    // person closes the window.
    const command = new Worker(
      `const { workerData } = require("node:worker_threads");
      const { code, path, act, words } = workerData;
      import(code).then(({ RimokonClient }) =>
        new RimokonClient(path)[act](...words));`,
      {
        eval: true,
        workerData: {
          code: new URL("../src/rimokon.ts", import.meta.url).href,
          path: fake.path,
          act,
          words,
        },
      },
    );
    const started = await held;
    await command.terminate();
    await started.letGo();
  }
});

test("a level goes to the program as it takes it, and one that isn't a level doesn't go", async (t) => {
  const fake = await fakeClient(t);
  for (const [typed, level, shown] of [
    ["0", "0", "0"],
    ["100", "100", "100"],
    [" 37 ", "37", "37"],
    ["37 %", "37", "37"],
    ["-35 dB", "-35dB", "-35 dB"],
    ["-35.5dB", "-35.5dB", "-35.5 dB"],
    ["−35,5 db", "-35.5dB", "-35.5 dB"],
    ["0 dB", "0dB", "0 dB"],
    ["+5 dB", "+5dB", "+5 dB"],
    ["-79.5 dB", "-79.5dB", "-79.5 dB"],
    ["+18 dB", "+18dB", "+18 dB"],
    ["Minimum", "min", "minimum"],
    // the digits of Arabic and Persian keyboards
    ["٣٧", "37", "37"],
    ["۱۰۰٪", "100", "100"],
    ["-٣٥٫٥ dB", "-35.5dB", "-35.5 dB"],
  ]) {
    assert.equal(await fake.client.setVolume("living", typed), shown);
    const sent = (await fake.calls()).at(-1).args;
    assert.deepEqual(sent, ["-t", "=living", "vol", level], typed);
  }
  const before = (await fake.calls()).length;
  for (const [typed, advice] of [
    ...["", " ", "101", "-1", "-35", "5.5", "007", "NaN", "up", "dB"].map(
      (typed) => [typed, /0 to 100.*decibels.*receiver/],
    ),
    ...["--help", "5;off", "1\n2", "-35.25 dB"].map((typed) => [
      typed,
      /0 to 100/,
    ]),
    // a minus that was forgotten would be very loud
    ["5.5 dB", /^Type the sign too: -5\.5 dB, or \+5\.5 dB for louder/],
    ["18 dB", /^Type the sign too: -18 dB, or \+18 dB for louder/],
    // no advice that leads to another refusal
    ["18.5 dB", /^Type the sign too: -18\.5 dB\.$/],
    ["35 dB", /^Type the sign too: -35 dB\.$/],
    ["80 dB", /-79\.5 to \+18/],
    ["34.3 dB", /-79\.5 to \+18.*half/],
    ["-34.3 dB", /-79\.5 to \+18.*half/],
    ["-80 dB", /-79\.5 to \+18/],
    ["+18.5 dB", /-79\.5 to \+18/],
  ])
    await assert.rejects(fake.client.setVolume("living", typed), (error) => {
      assert.ok(error instanceof RimokonError, typed);
      assert.match(error.message, advice, typed);
      return true;
    });
  assert.equal((await fake.calls()).length, before);
});

test("the level that the TV got to is said, not only the one that was typed", async (t) => {
  for (const [typed, out, said] of [
    ["50", "50\n", "50"],
    // an Android TV that goes to 15, or one that a limit stops below 50
    ["50", "15\n", "15, not 50"],
    // its keys go in steps, which can miss a level
    ["0", "3\n", "3, not 0"],
    ["30 %", "31\n", "31, not 30"],
    // most TVs and speakers take a level, and the program prints nothing
    ["50", "", "50"],
    ["50", "secret\n", "50"],
  ]) {
    const level = parseInt(typed);
    const fake = await fakeClient(t, { [`-t =living vol ${level}`]: { out } });
    assert.equal(await fake.client.setVolume("living", typed), said);
    assert.equal((await fake.calls()).length, 1);
  }
});

test("a volume is read as the TV or its speaker counts: to 100, or in decibels", async (t) => {
  for (const [out, volume] of [
    ["42", "42"],
    ["0", "0"],
    ["volume:  12 (muted)", "12 (muted)"],
    ["-34.5 dB", "-34.5 dB"],
    ["0 dB", "0 dB"],
    ["3 dB", "3 dB"],
    ["minimum", "minimum"],
  ]) {
    const fake = await fakeClient(t, { "-t =living vol": { out: out + "\n" } });
    assert.equal(await fake.client.volume("living"), volume);
  }
  for (const out of ["?", "", "101", "secret", "-34.5", "42\n43"]) {
    const fake = await fakeClient(t, { "-t =living vol": { out: out + "\n" } });
    await assert.rejects(fake.client.volume("living"), (error) => {
      assert.match(error.message, /gave no volume.*may be off/, out);
      assert.doesNotMatch(error.message, /secret/);
      return true;
    });
  }
});

test("a level that the TV's sound can't take says how it counts, and its level now", async (t) => {
  const refused = { code: 2, err: "secret" };
  for (const [typed, level, reading, advice] of [
    ["30", "30", { out: "-34.5 dB\n" }, /receiver.*decibels.*at -34\.5 dB/],
    ["30", "30", { out: "minimum\n" }, /receiver.*decibels.*-60 dB/],
    ["-35 dB", "-35dB", { out: "12\n" }, /0 to 100.*at 12\./],
    ["min", "min", { out: "volume:  12 (muted)\n" }, /0 to 100.*at 12/],
    // refused for another reason, or nobody knows how it counts
    ["30", "30", { out: "12\n" }, /can't do that/],
    ["-35 dB", "-35dB", { out: "-34.5 dB\n" }, /can't do that/],
    ["30", "30", { out: "?\n" }, /can't do that/],
    ["30", "30", { code: 1, err: "secret" }, /can't do that/],
  ]) {
    const fake = await fakeClient(t, {
      [`-t =living vol ${level}`]: refused,
      "-t =living vol": reading,
    });
    await assert.rejects(fake.client.setVolume("living", typed), (error) => {
      assert.ok(error instanceof RimokonError);
      assert.match(error.message, advice);
      assert.doesNotMatch(error.message, /secret/);
      return true;
    });
    assert.deepEqual(
      (await fake.calls()).map((c) => c.args.slice(3)),
      [[level], []],
    );
  }
  // a receiver that doesn't answer isn't asked again
  const off = await fakeClient(t, { "-t =living vol -35dB": { code: 1 } });
  await assert.rejects(off.client.setVolume("living", "-35 dB"), /may be off/);
  assert.equal((await off.calls()).length, 1);
});
