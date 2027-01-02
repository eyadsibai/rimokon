import assert from "node:assert/strict";
import { once } from "node:events";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { addAbortSignal } from "node:stream";
import { tmpdir } from "node:os";
import { join } from "node:path";

export const TVs = [
  { name: "living", kind: "lg", current: true },
  { name: "bedroom", kind: "samsung", current: false },
];

// The program of fakeRimokon. Its files are beside it, so it needs nothing from
// its environment, which it writes down with its arguments and its input. Like
// the real one it ends when nobody reads its output any more: writeSync throws.
const program = `const fs = require("node:fs"), net = require("node:net"), path = require("node:path");
const dir = path.dirname(process.argv[1]), args = process.argv.slice(2);
const input = fs.readFileSync(0, "utf8");
fs.appendFileSync(path.join(dir, "calls.jsonl"), JSON.stringify({ args, input, env: process.env }) + "\\n");
const answer = JSON.parse(fs.readFileSync(path.join(dir, "answers.json")))[args.join(" ")] || {};
function say() {
  process.exitCode = answer.code || 0;
  if (answer.out) fs.writeSync(1, answer.out);
  if (answer.err) fs.writeSync(2, answer.err);
  if (answer.dies) process.kill(process.pid, "SIGKILL");
}
const hold = path.join(dir, "hold");
if (answer.hold === "child") {
  const wait = 'process.on("SIGTERM", () => {}); require("node:net").connect(process.argv[1])';
  require("node:child_process").spawn(process.execPath, ["-e", wait, hold], { stdio: "ignore" });
} else if (answer.hold) {
  if (answer.hold === "deaf") process.on("SIGTERM", () => {});
  const test = net.connect(hold);
  test.once("data", () => {
    say();
    test.end("done");
  });
} else say();
`;

// A program that only answers what answers.json says, by its arguments. No
// Rimokon, Raycast account, TV or network is used.
// An answer has out, err and code, and with dies the program is killed after it. With
// hold it comes when the test says so (see held). With hold "deaf" the program goes on
// when it's asked to stop, and with "child" one that it started waits and does so.
export async function fakeRimokon(t, answers = {}) {
  const dir = await mkdtemp(join(tmpdir(), "raycast-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const path = join(dir, "rimokon with spaces");
  const say = (more) =>
    writeFile(
      join(dir, "answers.json"),
      JSON.stringify({
        "tvs --json": { out: JSON.stringify(TVs) },
        "--complete help": {
          out: "help\non\noff\nvol\ncast\nsettings\nconfig\nall\n",
        },
        scenes: { out: "movie\nnight\n" },
        ...more,
      }),
    );
  await say(answers);
  // (a script's first line can't name a Node in a folder with a space, as fnm's
  // on a Mac)
  const fake = join(dir, "fake.cjs");
  await writeFile(fake, program);
  const start = `#!/bin/sh\nexec "${process.execPath}" "${fake}" "$@"\n`;
  await writeFile(path, start, { mode: 0o700 });
  const waiting = new Set();
  const holds = createServer((run) => {
    waiting.add(run);
    run.on("error", () => {}); // it was stopped
  });
  holds.listen(join(dir, "hold"));
  await once(holds, "listening");
  t.after(() => {
    for (const run of waiting) run.destroy();
    holds.close();
  });
  return {
    dir,
    path,
    say,
    // held comes when a run of the program waits. letGo has it answer, and comes
    // when it has; gone comes when it was stopped instead. Each has a deadline: a
    // test that waits for ever doesn't say what is wrong.
    held: async () => {
      const soon = () => ({ signal: AbortSignal.timeout(10_000) });
      const [run] = await once(holds, "connection", soon());
      return {
        letGo: async () => {
          run.write("go");
          let said = "";
          for await (const part of addAbortSignal(soon().signal, run))
            said += part;
          assert.equal(said, "done", "the program stopped before its end");
        },
        gone: () => run.destroyed || once(run.resume(), "close", soon()),
      };
    },
    calls: async () => {
      const raw = await readFile(join(dir, "calls.jsonl"), "utf8").catch(
        (e) => {
          if (e.code === "ENOENT") return "";
          throw e;
        },
      );
      return raw
        .trim()
        .split("\n")
        .filter(Boolean)
        .map((s) => JSON.parse(s));
    },
  };
}
