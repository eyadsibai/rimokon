import { spawn } from "node:child_process";
import { constants } from "node:fs";
import { access, stat } from "node:fs/promises";
import { homedir } from "node:os";
import { dirname, isAbsolute, join } from "node:path";

export interface TV {
  name: string;
  kind: string;
  current: boolean;
}

// Only messages we construct ourselves are displayed. Child stdout and stderr
// may contain private paths, scene text, or links; never attach them to errors.
// exit is the code that the program ended with, when that was the failure.
export class RimokonError extends Error {
  readonly exit?: number;
  constructor(message: string, exit?: number) {
    super(message);
    this.exit = exit;
  }
}

// NotInstalled is that there's no program where its installers put it.
export class NotInstalled extends RimokonError {}

const tvName = /^[a-z0-9_]+$/;
// (with the joiners that Persian and Hindi have inside a word)
const sceneName = /^[\p{L}\p{N}_][\p{L}\p{M}\p{N}\p{Join_Control}_-]*$/u;
export const binDirectories = (home: string) => [
  join(home, ".local/bin"),
  "/opt/homebrew/bin",
  "/usr/local/bin",
];

async function executable(path: string): Promise<boolean> {
  try {
    await access(path, constants.X_OK);
    return (await stat(path)).isFile();
  } catch {
    return false;
  }
}

export async function findRimokon(
  preference?: string,
  folders = binDirectories(homedir()),
): Promise<string> {
  if (preference) {
    if (!isAbsolute(preference))
      throw new RimokonError(
        "Set the full path to rimokon in the extension's preferences. It starts with a slash.",
      );
    if (!(await executable(preference)))
      throw new RimokonError(
        "The path to rimokon in the extension's preferences could not be opened.",
      );
    return preference;
  }
  for (const folder of folders) {
    const path = join(folder, "rimokon");
    if (await executable(path)) return path;
  }
  throw new NotInstalled(
    "Install Rimokon with Homebrew, then open this command again. If it is somewhere else, set its path in the extension's preferences.",
  );
}

// A stale stored selection never resolves to a prefix or silently picks a
// different room. The UI asks the user to choose again.
export function selectedTV(tvs: TV[], saved?: string): string {
  if (saved) return tvs.some((tv) => tv.name === saved) ? saved : "";
  return (
    tvs.find((tv) => tv.current)?.name ?? (tvs.length === 1 ? tvs[0].name : "")
  );
}

// volumeLevel is what the program takes for what a person typed: a level from 0
// to 100, or decibels for a TV whose sound goes to a receiver. A number without
// its unit never becomes decibels, and a sign that's missing is asked for: 35 dB
// for -35 dB would be as loud as the receiver gets.
function volumeLevel(typed: string): string {
  const text = typed
    .trim()
    // the digits, the percent sign and the decimal point of Arabic and Persian
    .replace(/[\u0660-\u0669\u06f0-\u06f9]/g, (digit) =>
      String(digit.charCodeAt(0) & 15),
    )
    .replace("\u066a", "%")
    .replace(/[,\u066b]/, ".")
    .replace(/[−–]/g, "-");
  const percentage = /^(0|[1-9][0-9]?|100)\s*%?$/.exec(text);
  if (percentage) return percentage[1];
  if (/^min(?:imum)?$/i.test(text)) return "min";
  const decibels = /^([+-]?)([0-9]{1,2}(?:\.[0-9])?)\s*dB$/i.exec(text);
  if (!decibels)
    throw new RimokonError(
      "Type 0 to 100, or decibels such as -40 dB for a receiver.",
    );
  const [, sign, size] = decibels;
  const level = Number((sign || "-") + size);
  if (level < -79.5 || level > 18 || !Number.isInteger(level * 2))
    throw new RimokonError(
      "Decibels go from -79.5 to +18, in steps of a half.",
    );
  if (!sign && level)
    throw new RimokonError(
      `Type the sign too: -${size} dB` +
        (level < -18 ? "." : `, or +${size} dB for louder than 0 dB.`),
    );
  return `${sign}${size}dB`;
}

const inDecibels = (level: string) => /dB|min/.test(level);

function target(tv: string): string[] {
  if (typeof tv !== "string" || !tvName.test(tv))
    throw new RimokonError("Choose a TV first.");
  return ["-t", `=${tv}`];
}

// The variables that give a TV another address for one command. The list is the
// program's own: AddressVariables in core/internal/shared/config, and a test in
// core/internal/ci compares them.
export const addressVariables = [
  "RIMOKON_LG_HOST",
  "RIMOKON_SAMSUNG_HOST",
  "RIMOKON_ANDROIDTV_HOST",
  "RIMOKON_FIRETV_HOST",
  "RIMOKON_ROKU_HOST",
  "RIMOKON_CAST_HOST",
  "RIMOKON_CEC_ADAPTER",
];

// The variables that pick a TV, a speaker or a scene's own run for one command.
const selectionVariables = [
  "RIMOKON_TV",
  "RIMOKON_TV_KIND",
  "RIMOKON_TV_HOST",
  "RIMOKON_SPEAKER",
  "RIMOKON_SCENE_TV",
  "RIMOKON_SCENES",
];

function environment(
  env: NodeJS.ProcessEnv,
  rimokonPath: string,
): NodeJS.ProcessEnv {
  const result = { ...env };
  // Raycast selection belongs to this extension. Do not inherit a one-off
  // shell command's selection or address override. Rimokon still reads the
  // user's own saved config and keeps its normal per-device policy.
  for (const name of [...selectionVariables, ...addressVariables])
    delete result[name];
  result.PATH = [
    ...new Set(
      [
        dirname(rimokonPath),
        ...binDirectories(env.HOME || homedir()),
        ...(env.PATH || "").split(":"),
        "/usr/bin",
        "/bin",
        "/usr/sbin",
        "/sbin",
      ].filter(isAbsolute),
    ),
  ].join(":");
  return result;
}

// What a person reads after a failure, beside the name of what failed. Raycast has
// one line for both, so the first words have to say it. The program's own words
// are in its log.
const why = "Run rimokon logs in Terminal to see why.";
// Rimokon's settings can limit the volume for the night. Nothing goes louder then.
const held = `It may be off, or a volume limit is on. ${why}`;

type Output = "pipe" | "ignore";

interface Request {
  args: string[];
  input?: string;
  failed?: string;
  refused?: string; // for what the program or the TV doesn't take (exit 2)
}

// The longest that a program gets. Opening an app may wake the TV first, and take up
// to three minutes: AppLaunchWait in core/internal/device, and a test in
// core/internal/ci compares them.
const longest = 200_000;

export class RimokonClient {
  private readonly path: string;
  private readonly env: NodeJS.ProcessEnv;
  private readonly timeout: number;

  constructor(path: string, env = process.env, timeout = longest) {
    this.path = path;
    this.env = environment(env, path);
    this.timeout = timeout;
  }

  // ask runs the program for what it prints.
  private ask(request: Request) {
    return this.run(request, "pipe");
  }

  // act runs it for what it does. Nobody reads its output then: Raycast unloads a
  // command some time after its window closes, and a program that prints to a
  // reader who is gone stops, in the middle of a scene.
  private async act(request: Request): Promise<void> {
    await this.run(request, "ignore");
  }

  private async run(
    {
      args,
      input,
      failed = `It may be off. ${why}`,
      refused = `The TV can't do that, or isn't set up any more. ${why}`,
    }: Request,
    answer: Output,
    messages = answer,
  ): Promise<{ out: string; err: string }> {
    if (!isAbsolute(this.path))
      throw new RimokonError(
        "Choose an absolute path to the Rimokon executable.",
      );
    return new Promise((resolve, reject) => {
      // Rimokon can run a scene's lines as child processes. A private process
      // group keeps a timed-out scene from continuing after we report failure.
      // Rimokon's own long-lived caster service detaches from that group.
      const child = spawn(this.path, args, {
        env: this.env,
        shell: false,
        detached: true,
        stdio: [input === undefined ? "ignore" : "pipe", answer, messages],
      });
      const out: Buffer[] = [],
        err: Buffer[] = [];
      let failure: RimokonError | undefined;
      let force: NodeJS.Timeout | undefined;
      let finished = false;
      const deadline = setTimeout(
        () =>
          abort(
            new RimokonError(
              "Rimokon timed out. Check the TV before trying again.",
            ),
          ),
        this.timeout,
      );

      function signalGroup(signal: NodeJS.Signals) {
        if (child.pid === undefined) return;
        try {
          process.kill(-child.pid, signal);
        } catch {
          /* the process may have exited already */
        }
      }

      function finish(error?: RimokonError) {
        if (finished) return;
        finished = true;
        clearTimeout(deadline);
        clearTimeout(force);
        if (error) reject(error);
        else
          resolve({
            out: Buffer.concat(out).toString("utf8"),
            err: Buffer.concat(err).toString("utf8"),
          });
      }

      function abort(error: RimokonError) {
        if (finished || failure) return;
        failure = error;
        signalGroup("SIGTERM");
        force = setTimeout(() => {
          signalGroup("SIGKILL");
          for (const pipe of child.stdio) pipe?.destroy();
          finish(error);
        }, 500);
      }

      function collect(chunks: Buffer[]) {
        let size = 0;
        return (chunk: Buffer) => {
          if (failure) return;
          size += chunk.length;
          if (size > 1024 * 1024)
            abort(
              new RimokonError(
                "Rimokon returned too much output. Check the device before trying again.",
              ),
            );
          else chunks.push(chunk);
        };
      }

      child.stdout?.on("data", collect(out));
      child.stderr?.on("data", collect(err));
      child.on("error", () =>
        finish(
          new RimokonError(
            "Rimokon could not run. Check its executable and try rimokon doctor in Terminal.",
          ),
        ),
      );
      child.on("close", (code) => {
        if (failure) {
          signalGroup("SIGKILL");
          finish(failure);
        } else if (code === 0) finish();
        else if (code !== null)
          finish(new RimokonError(code === 2 ? refused : failed, code));
        else
          finish(
            new RimokonError(
              "Rimokon stopped unexpectedly. Check the device before trying again.",
            ),
          );
      });
      child.stdin?.on("error", () =>
        abort(
          new RimokonError(
            "Rimokon stopped reading the request. Check the TV before trying again.",
          ),
        ),
      );
      child.stdin?.end(input);
    });
  }

  async tvs(): Promise<TV[]> {
    const failed =
      "Rimokon could not list your TVs. Run rimokon tvs in Terminal to see why.";
    const args = ["tvs", "--json"];
    const { out } = await this.ask({ args, failed, refused: failed });
    let parsed: unknown;
    try {
      parsed = JSON.parse(out);
    } catch {
      throw new RimokonError("Rimokon returned an invalid TV list.");
    }
    if (!Array.isArray(parsed))
      throw new RimokonError("Rimokon returned an invalid TV list.");
    const names = new Set<string>();
    return parsed.map((row: unknown) => {
      if (
        !row ||
        typeof row !== "object" ||
        !("name" in row) ||
        typeof row.name !== "string" ||
        !tvName.test(row.name) ||
        !("kind" in row) ||
        typeof row.kind !== "string" ||
        !("current" in row) ||
        typeof row.current !== "boolean" ||
        names.has(row.name)
      ) {
        throw new RimokonError("Rimokon returned an invalid TV list.");
      }
      names.add(row.name);
      return { name: row.name, kind: row.kind, current: row.current };
    });
  }

  async power(tv: string, on: boolean): Promise<void> {
    await this.act({
      args: [...target(tv), on ? "on" : "off"],
      failed: on ? why : undefined, // that it may be off is known
    });
  }

  // volume is the level as the TV or its speaker counts it: "42", "-34.5 dB", or
  // "minimum" for a receiver at its lowest.
  async volume(tv: string): Promise<string> {
    const { out } = await this.ask({ args: [...target(tv), "vol"] });
    const level = out.trim();
    if (!/^([0-9]|[1-9][0-9]|100|-?[0-9]{1,2}(\.5)? dB|minimum)$/.test(level))
      throw new RimokonError("It gave no volume. It may be off.");
    return level;
  }

  // setVolume sets the level that a person typed, and says which one the TV got to:
  // "50", or "15, not 50". Some TVs have only volume keys. They go up to their own
  // loudest level, and can miss one in between.
  async setVolume(tv: string, typed: string): Promise<string> {
    const level = volumeLevel(typed);
    const request = { args: [...target(tv), "vol", level], failed: held };
    try {
      // For such a TV the program prints the level, last of all.
      const { out } = await this.run(request, "pipe", "ignore");
      const reached = out.trim();
      if (/^[0-9]{1,3}$/.test(reached) && reached !== level)
        return `${reached}, not ${level}`;
    } catch (error) {
      if (error instanceof RimokonError && error.exit === 2)
        await this.countsOtherwise(tv, level);
      throw error;
    }
    return level === "min" ? "minimum" : level.replace("dB", " dB");
  }

  // countsOtherwise explains the refusal of a level from 0 to 100 by a receiver,
  // which takes decibels alone, and of decibels by everything else.
  private async countsOtherwise(tv: string, level: string): Promise<void> {
    const now = await this.volume(tv).catch(() => "");
    if (!now || inDecibels(now) === inDecibels(level)) return;
    if (!inDecibels(now))
      throw new RimokonError(`This TV counts from 0 to 100. It is at ${now}.`);
    throw new RimokonError(
      "The receiver counts in decibels. " +
        (now === "minimum"
          ? "Type a level such as -60 dB."
          : `It is at ${now}. Type a level like that.`),
    );
  }

  async stepVolume(tv: string, direction: "up" | "down"): Promise<void> {
    await this.act({
      args: [...target(tv), "vol", direction],
      failed: direction === "up" ? held : undefined,
    });
  }

  async mute(tv: string, on: boolean): Promise<void> {
    await this.act({
      args: [...target(tv), on ? "mute" : "unmute"],
      failed: on ? undefined : held,
    });
  }

  async cast(tv: string, files: string[]): Promise<void> {
    const args = [...target(tv), "cast", "play", "--stdin"];
    if (!Array.isArray(files) || !files.length)
      throw new RimokonError("Choose a file to cast.");
    for (const file of files) {
      if (!isAbsolute(file) || /[\0\r\n]/.test(file))
        throw new RimokonError(
          "A file whose name has a line break can't be cast from here.",
        );
      if (!(await stat(file).catch(() => undefined))?.isFile())
        throw new RimokonError(
          "A chosen file is missing, or isn't a regular file.",
        );
    }
    await this.act({
      args,
      input: files.join("\n") + "\n",
      failed: why,
    });
  }

  async scenes(): Promise<string[]> {
    // The completion API enumerates precisely the installed CLI's commands.
    // This avoids maintaining a stale list that might run a new command when
    // the user intended to run a scene of that same name.
    const noCommands =
      "Rimokon did not report its command list. Update Rimokon before running scenes.";
    const { out: topics } = await this.ask({
      args: ["--complete", "help"],
      failed: noCommands,
      refused: noCommands,
    });
    const commands = new Set(topics.trim().split(/\s+/));
    if (
      !["help", "on", "off", "vol", "cast", "all", "config"].every((name) =>
        commands.has(name),
      )
    )
      throw new RimokonError(noCommands);
    const failed =
      "Rimokon could not list your scenes. Run rimokon scenes in Terminal to see why.";
    const args = ["scenes"];
    const { out, err } = await this.ask({ args, failed, refused: failed });
    if (err.trim())
      throw new RimokonError(
        "Rimokon reported a scene listing problem. Run rimokon scenes in Terminal and rename conflicting scenes.",
      );
    return [
      ...new Set(
        out
          .split(/\r?\n/)
          .filter((name) => sceneName.test(name) && !commands.has(name)),
      ),
    ];
  }

  async runScene(tv: string, scene: string): Promise<void> {
    const args = target(tv);
    if (!sceneName.test(scene) || !(await this.scenes()).includes(scene))
      throw new RimokonError(
        "This scene is no longer there. Open Run Scene again.",
      );
    const failed = `It did not finish. ${why}`;
    await this.act({ args: [...args, scene], failed, refused: failed });
  }
}

export async function openRemote(
  open: (url: string, application: string) => Promise<void>,
): Promise<void> {
  try {
    await open("rimokon://remote", "tv.beam.Beam");
  } catch {
    throw new RimokonError("Install the Rimokon app with Homebrew first.");
  }
}
