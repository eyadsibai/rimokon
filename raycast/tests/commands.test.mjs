import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import { readFile, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import test from "node:test";
import { binDirectories } from "../src/rimokon.ts";
import { TVs, fakeRimokon } from "./fake.mjs";
import { launch, run, start } from "./launch.mjs";
import { raycast } from "./raycast.mjs";

// The command files themselves, each opened and used as a person does it, with
// stand-ins for Raycast, React and the program.

async function raycastWith(t, answers) {
  const fake = await fakeRimokon(t, answers);
  start(fake.path);
  return {
    ...fake,
    // what the program was told to do, without what it was asked
    told: async () =>
      (await fake.calls())
        .filter((call) => call.args[0] === "-t")
        .map((call) => call.args.slice(1)),
  };
}

const toast = () => {
  const { style, title, message } = raycast.toasts.at(-1);
  // Raycast has one line for a toast, which it shares with the name of the action:
  // about 80 characters, in the pictures of its documentation. What comes after
  // the first sentence may be cut off.
  const [first] = `${title} ${message ?? ""}`.split(/(?<=\.) /);
  assert.ok(first.length <= 80, first);
  return [style, title, ...(message === undefined ? [] : [message])];
};

const manifest = JSON.parse(
  await readFile(new URL("../package.json", import.meta.url), "utf8"),
);
const views = manifest.commands.filter((command) => command.mode === "view");

test("every command of the manifest opens, and only asks for the TVs", async (t) => {
  for (const { name, mode } of manifest.commands) {
    const fake = await raycastWith(t);
    if (mode === "no-view") {
      await run(name);
    } else {
      const screen = await (await launch(name)).loaded();
      assert.equal(screen.empty, undefined, name);
      assert.ok(screen.actions().length, name);
      // the store's guide: an icon for each action, a hint in each text field
      for (const action of screen.actions())
        assert.ok(action.icon, `${name}: ${action.title}`);
      for (const field of screen.fields)
        if (field.shown === "Form.TextField") assert.ok(field.placeholder);
      screen.close();
    }
    assert.deepEqual(await fake.told(), [], name);
    assert.deepEqual(raycast.toasts, [], name);
  }
});

test("a command that still looks for the TVs looks as it will", async (t) => {
  for (const { name } of views) {
    const fake = await raycastWith(t, {
      "tvs --json": { out: JSON.stringify(TVs), hold: true },
    });
    const held = fake.held();
    const screen = await launch(name);
    const program = await held;
    const { view } = screen;
    assert.equal(screen.loading, true, name);
    assert.equal(screen.empty, undefined, name);
    await program.letGo();
    await screen.loaded();
    assert.deepEqual(screen.view, view, name);
    if (view[0] === "List") assert.ok(view[1], `${name}: a hint to search`);
  }
});

for (const [command, title, word] of [
  ["turn-tv-on", "Turn TV on", "on"],
  ["turn-tv-off", "Turn TV off", "off"],
])
  test(`${title} turns ${word} the TV that Return is pressed on`, async (t) => {
    const fake = await raycastWith(t);
    const screen = await (await launch(command)).loaded();
    assert.deepEqual(screen.items, [
      { title: "Living", marks: ["Selected"] },
      { title: "Bedroom", marks: [] },
    ]);
    await screen.pressReturn();
    assert.deepEqual(toast(), ["SUCCESS", `Living: power ${word} requested`]);
    await screen.press(title, "Bedroom");
    assert.deepEqual(toast(), ["SUCCESS", `Bedroom: power ${word} requested`]);
    assert.deepEqual(await fake.told(), [
      ["=living", word],
      ["=bedroom", word],
    ]);
  });

test("the TV chosen in Switch TV is the next commands' TV", async (t) => {
  const fake = await raycastWith(t);
  const choice = await (await launch("switch-tv")).loaded();
  await choice.press("Select TV in Raycast", "Bedroom");
  assert.deepEqual(toast(), ["SUCCESS", "Bedroom selected in Raycast"]);
  assert.deepEqual(choice.items, [
    { title: "Bedroom", marks: ["Selected"] },
    { title: "Living", marks: [] },
  ]);
  choice.close();
  // choosing tells no TV anything, and leaves the program's own default alone
  assert.deepEqual(
    (await fake.calls()).map((call) => call.args),
    [["tvs", "--json"]],
  );

  const off = await (await launch("turn-tv-off")).loaded();
  assert.equal(off.items[0].title, "Bedroom");
  await off.pressReturn();
  const volume = await (await launch("tv-volume")).loaded();
  assert.equal(volume.tv, "Bedroom");
  await volume.press("Mute");
  const scene = await (await launch("run-scene")).loaded();
  await scene.press("Run Scene", "movie");
  const file = join(fake.dir, "film.mp4");
  await writeFile(file, "a film");
  const cast = await (await launch("cast-file")).loaded();
  cast.fill("Video files", [file]);
  await cast.pressReturn();
  assert.deepEqual(await fake.told(), [
    ["=bedroom", "off"],
    ["=bedroom", "mute"],
    ["=bedroom", "movie"],
    ["=bedroom", "cast", "play", "--stdin"],
  ]);
});

test("a TV that was chosen and is gone has to be chosen again", async (t) => {
  const fake = await raycastWith(t);
  raycast.storage.set("selected-tv", "attic");
  const off = await (await launch("turn-tv-off")).loaded();
  assert.deepEqual(
    off.items.flatMap((item) => item.marks),
    [],
  );
  const volume = await (await launch("tv-volume")).loaded();
  assert.equal(volume.tv, "Choose a TV");
  await volume.press("Mute");
  assert.deepEqual(toast(), ["FAILURE", "Muting failed", "Choose a TV first."]);
  const scene = await (await launch("run-scene")).loaded();
  await scene.press("Run Scene", "movie");
  assert.equal(toast()[2], "Choose a TV first.");
  assert.deepEqual(await fake.told(), []);

  await volume.pickTV("Bedroom");
  await volume.press("Mute");
  assert.deepEqual(await fake.told(), [["=bedroom", "mute"]]);
});

test("only one action runs at a time, and the next one works", async (t) => {
  const fake = await raycastWith(t, { "-t =living off": { hold: true } });
  const screen = await (await launch("turn-tv-off")).loaded();
  const held = fake.held();
  const first = screen.pressReturn();
  const program = await held; // it's with the TV now
  assert.equal(screen.loading, true);
  const more = [screen.pressReturn(), screen.press("Turn TV off", "Bedroom")];
  assert.equal(raycast.toasts.length, 1);
  assert.deepEqual(toast(), ["ANIMATED", "Turning Living off"]);

  await program.letGo();
  await Promise.all([first, ...more]);
  await screen.until(() => !screen.loading);
  assert.deepEqual(toast(), ["SUCCESS", "Living: power off requested"]);
  await screen.press("Turn TV off", "Bedroom");
  assert.deepEqual(await fake.told(), [
    ["=living", "off"],
    ["=bedroom", "off"],
  ]);
});

test("an action that fails says so without the program's words, and can be tried again", async (t) => {
  const fake = await raycastWith(t, {
    "-t =living on": { code: 1, err: "secret 192.0.2.7" },
  });
  const screen = await (await launch("turn-tv-on")).loaded();
  await screen.pressReturn();
  const [style, title, message] = toast();
  assert.deepEqual([style, title], ["FAILURE", "Turning Living on failed"]);
  assert.equal(message, "Run rimokon logs in Terminal to see why.");
  assert.doesNotMatch(JSON.stringify(raycast.toasts), /secret/);
  await fake.say({});
  await screen.pressReturn();
  assert.deepEqual(toast(), ["SUCCESS", "Living: power on requested"]);
});

test("an error that nobody expected is not shown in its own words", async (t) => {
  await raycastWith(t);
  const screen = await (await launch("switch-tv")).loaded();
  raycast.storage.set = () => {
    throw new Error("secret /Users/somebody");
  };
  await screen.pressReturn();
  assert.equal(toast()[0], "FAILURE");
  assert.doesNotMatch(JSON.stringify(raycast.toasts), /secret/);
});

test("without the program, or a TV, every command says what to do", async (t) => {
  for (const { name } of views) {
    const fake = await raycastWith(t);
    raycast.preferences.rimokonPath = join(fake.dir, "missing");
    const screen = await (await launch(name)).loaded();
    assert.match(screen.empty.description, /could not be opened/, name);
    await screen.press("Open Extension Preferences");
    assert.equal(raycast.preferencesOpened, 1, name);
  }
  for (const { name } of views) {
    await raycastWith(t, { "tvs --json": { out: "[]" } });
    const screen = await (await launch(name)).loaded();
    assert.equal(screen.empty.title, "No TVs configured", name);
    assert.match(screen.empty.description, /rimokon setup/, name);
    await screen.pressReturn();
    assert.deepEqual(raycast.copied, ["rimokon setup"], name);
  }
});

const installed = binDirectories("/").some((folder) =>
  existsSync(join(folder, "rimokon")),
);
test(
  "where Rimokon isn't installed, every command gives the command that installs it",
  { skip: installed && "it is installed here" },
  async (t) => {
    const { HOME } = process.env;
    t.after(() => (process.env.HOME = HOME));
    for (const { name } of views) {
      const fake = await raycastWith(t);
      process.env.HOME = fake.dir;
      raycast.preferences = {};
      const screen = await (await launch(name)).loaded();
      assert.equal(screen.empty.title, "Rimokon isn't installed", name);
      assert.match(screen.empty.description, /Homebrew.*preferences/, name);
      await screen.pressReturn();
      assert.deepEqual(raycast.copied, [
        "brew install --cask eyadsibai/tap/rimokon",
      ]);
      await screen.press("Open Installation Guide");
      assert.match(raycast.opened[0][0], /^https:.*rimokon#install$/);
      await screen.press("Open Extension Preferences");
      assert.equal(raycast.preferencesOpened, 1, name);
    }
  },
);

test("TV Volume sets, steps, mutes and reads the volume, and says what it did", async (t) => {
  const fake = await raycastWith(t, { "-t =bedroom vol": { out: "42\n" } });
  const screen = await (await launch("tv-volume")).loaded();
  await screen.pickTV("Bedroom");
  screen.fill("Volume", "37");
  await screen.pressReturn();
  assert.deepEqual(toast(), ["SUCCESS", "Volume set to 37"]);
  for (const [action, done] of [
    ["Volume up", "Volume raised"],
    ["Volume Down", "Volume lowered"],
    ["Mute", "Muted"],
    ["Unmute", "Unmuted"],
    ["Read Current Volume", "Volume: 42"],
  ]) {
    await screen.press(action);
    assert.deepEqual(toast(), ["SUCCESS", done]);
  }
  const told = [
    ["=bedroom", "vol", "37"],
    ["=bedroom", "vol", "up"],
    ["=bedroom", "vol", "down"],
    ["=bedroom", "mute"],
    ["=bedroom", "unmute"],
    ["=bedroom", "vol"],
  ];
  assert.deepEqual(await fake.told(), told);
  screen.fill("Volume", "");
  await screen.pressReturn();
  assert.match(toast()[2], /0 to 100/);
  assert.deepEqual(await fake.told(), told);
});

test("TV Volume says the level that the TV got to, and that a limit can hold it", async (t) => {
  await raycastWith(t, {
    "-t =living vol 50": { out: "15\n" },
    "-t =living vol 20": { code: 1, err: "secret" },
  });
  const screen = await (await launch("tv-volume")).loaded();
  screen.fill("Volume", "50");
  await screen.pressReturn();
  assert.deepEqual(toast(), ["SUCCESS", "Volume set to 15, not 50"]);
  screen.fill("Volume", "20");
  await screen.pressReturn();
  assert.equal(toast()[0], "FAILURE");
  assert.match(toast()[2], /volume limit.*rimokon logs/);
});

test("TV Volume says a receiver's level in decibels, and takes one", async (t) => {
  const fake = await raycastWith(t, {
    "-t =living vol": { out: "-34.5 dB\n" },
    "-t =living vol 30": { code: 2, err: "secret" },
  });
  const screen = await (await launch("tv-volume")).loaded();
  await screen.press("Read Current Volume");
  assert.deepEqual(toast(), ["SUCCESS", "Volume: -34.5 dB"]);
  screen.fill("Volume", "30");
  await screen.pressReturn();
  assert.equal(toast()[0], "FAILURE");
  assert.match(toast()[2], /decibels.*-34\.5 dB/);
  screen.fill("Volume", "-36 dB");
  await screen.pressReturn();
  assert.deepEqual(toast(), ["SUCCESS", "Volume set to -36 dB"]);
  assert.deepEqual((await fake.told()).at(-1), ["=living", "vol", "-36dB"]);
});

test("Cast File sends the chosen files to the chosen TV, and none that is gone", async (t) => {
  const fake = await raycastWith(t);
  const files = [join(fake.dir, "one; --all.mp4"), join(fake.dir, "two.mp4")];
  for (const file of files) await writeFile(file, "a film");
  const screen = await (await launch("cast-file")).loaded();
  await screen.pressReturn();
  assert.equal(toast()[2], "Choose a file to cast.");
  await screen.pickTV("Bedroom");
  screen.fill("Video files", files);
  await screen.pressReturn();
  assert.deepEqual(toast(), ["SUCCESS", "Cast requested"]);
  await rm(files[1]);
  await screen.pressReturn();
  assert.match(toast()[2], /missing/);
  const sent = (await fake.calls()).filter((call) => call.input);
  assert.deepEqual(
    sent.map((call) => [call.args, call.input]),
    [[["-t", "=bedroom", "cast", "play", "--stdin"], files.join("\n") + "\n"]],
  );
});

test("Run Scene runs the scene for the TV picked beside the search bar", async (t) => {
  const fake = await raycastWith(t);
  const screen = await (await launch("run-scene")).loaded();
  assert.deepEqual(
    screen.items.map((item) => item.title),
    ["movie", "night"],
  );
  await screen.pickTV("Bedroom");
  await screen.press("Run Scene", "night");
  assert.deepEqual(toast(), ["SUCCESS", "Scene completed"]);
  assert.deepEqual(await fake.told(), [["=bedroom", "night"]]);

  // a search that finds none of them doesn't say that there are none
  screen.search("party");
  assert.equal(screen.empty.title, "No Results");
  await raycastWith(t, { scenes: { out: "" } });
  const none = await (await launch("run-scene")).loaded();
  assert.equal(none.empty.title, "No scenes available");
});

test("Open Remote opens the app's window, or says how to get the app", async (t) => {
  const fake = await raycastWith(t);
  await run("open-remote");
  assert.deepEqual(raycast.opened, [["rimokon://remote", "tv.beam.Beam"]]);
  assert.equal(raycast.windowClosed, 1);
  raycast.failOpen = true;
  await run("open-remote");
  assert.equal(toast()[0], "FAILURE");
  assert.match(toast()[2], /Install the Rimokon app/);
  raycast.toasts.at(-1).primaryAction.onAction();
  assert.deepEqual(raycast.copied, [
    "brew install --cask eyadsibai/tap/rimokon",
  ]);
  assert.equal(raycast.windowClosed, 1);
  assert.deepEqual(await fake.calls(), []);
});
