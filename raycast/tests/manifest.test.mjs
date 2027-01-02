import assert from "node:assert/strict";
import { access, readFile, readdir } from "node:fs/promises";
import { createRequire } from "node:module";
import test from "node:test";
import { addressVariables } from "../src/rimokon.ts";

const root = new URL("../", import.meta.url);
const read = (file) => readFile(new URL(file, root), "utf8");
const manifest = JSON.parse(await read("package.json"));
// the way that Raycast's own lint writes a title
const { titleCase } = createRequire(import.meta.url)(
  "../node_modules/@raycast/eslint-plugin/dist/title-case.js",
);

test("all seven commands have entry points and a local-only package manifest", async () => {
  assert.equal(manifest.private, true);
  assert.equal(manifest.name, "rimokon");
  assert.equal(manifest.title, "Rimokon");
  assert.equal(manifest.icon, "rimokon.png");
  assert.equal(manifest.preferences[0].name, "rimokonPath");
  assert.deepEqual(manifest.platforms, ["macOS"]);
  const expected = {
    "turn-tv-on": "view",
    "turn-tv-off": "view",
    "tv-volume": "view",
    "cast-file": "view",
    "open-remote": "no-view",
    "run-scene": "view",
    "switch-tv": "view",
  };
  assert.deepEqual(
    Object.fromEntries(manifest.commands.map((c) => [c.name, c.mode])),
    expected,
  );
  assert.equal(manifest.commands.length, 7);
  for (const command of manifest.commands) {
    await access(
      new URL(
        "src/" + command.name + (command.mode === "view" ? ".tsx" : ".ts"),
        root,
      ),
    );
    assert.ok(command.title && command.description);
  }
  assert.ok(
    !Object.values(manifest.scripts).some((s) => /\bpublish\b/.test(s)),
  );
});

// https://developers.raycast.com/basics/prepare-an-extension-for-store, as far as
// it can be checked here. The pictures for the store can only be taken on a Mac.
test("the manifest and its texts are as the store's guide asks", async () => {
  assert.equal(manifest.license, "MIT");
  assert.ok(manifest.categories.length);
  const { description } = manifest;
  assert.ok(description.length >= 50 && description.length <= 155, description);
  assert.match(description, /^[A-Z][^.]*\.$/, "one sentence");
  assert.doesNotMatch(description, /raycast/i);
  for (const { title, subtitle } of manifest.commands) {
    assert.equal(title, titleCase(title));
    // a title that doesn't say the program's name has it beside it
    assert.equal(subtitle, manifest.title, title);
  }
  for (const preference of manifest.preferences)
    if (preference.type === "textfield") assert.ok(preference.placeholder);
  const icon = await readFile(new URL("assets/" + manifest.icon, root));
  assert.equal(icon.readUInt32BE(16), 512);
  assert.equal(icon.readUInt32BE(20), 512);
  assert.deepEqual(await readdir(new URL("assets/", root)), [manifest.icon]);

  const [first, ...entries] = (await read("CHANGELOG.md"))
    .split("\n")
    .filter((line) => line.startsWith("#"));
  assert.equal(first, `# ${manifest.title} Changelog`);
  assert.ok(entries.length);
  for (const entry of entries)
    assert.match(
      entry,
      /^## \[.+\] - (\{PR_MERGE_DATE\}|\d{4}-\d{2}-\d{2})$/,
      entry,
    );
});

test("use the shipped Rimokon icon", async () => {
  const logo = await readFile(new URL("../assets/logo.png", root));
  assert.ok(logo.equals(await readFile(new URL("assets/rimokon.png", root))));
});

test("the README tells someone without Rimokon how to begin, and has every command", async () => {
  const readme = await read("README.md");
  assert.match(readme, /brew install --cask eyadsibai\/tap\/rimokon\n/);
  assert.match(readme, /rimokon setup\n/);
  for (const { title } of manifest.commands)
    assert.ok(readme.includes(`**${title}**`), title);
});

test("Run Scene explains which TV a line goes to, and where a cast goes", async () => {
  const line = (await read("README.md"))
    .split("\n")
    .find((text) => text.includes("**Run Scene**"));
  const { description } = manifest.commands.find((c) => c.name === "run-scene");
  for (const text of [line, description, await read("src/run-scene.tsx")]) {
    assert.match(text, /selected TV.*lines that don't name a TV/i);
    assert.match(text, /cast controls.*current player/i);
    assert.match(text, /RIMOKON_CAST_HOST.*play/i);
  }
});

test("Cast File explains that a saved address for casting comes first", async () => {
  assert.ok(addressVariables.includes("RIMOKON_CAST_HOST"));
  const readme = await read("README.md");
  assert.match(readme, /Cast File.*saved.*RIMOKON_CAST_HOST.*decides/i);
});
