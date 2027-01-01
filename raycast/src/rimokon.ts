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

const tvName = /^[a-z0-9_]+$/;
const sceneName = /^[A-Za-z0-9_][A-Za-z0-9_-]*$/;
const level = /^(?:0|[1-9][0-9]?|100)$/;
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
        "Set an absolute path to the Rimokon executable in Raycast preferences.",
      );
    if (!(await executable(preference)))
      throw new RimokonError(
        "The configured Rimokon executable could not be opened.",
      );
    return preference;
  }
  for (const folder of folders) {
    const path = join(folder, "rimokon");
    if (await executable(path)) return path;
  }
  throw new RimokonError(
    "Install Rimokon with Homebrew or set the executable path in Raycast preferences.",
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

function target(tv: string): string[] {
  if (typeof tv !== "string" || !tvName.test(tv))
    throw new RimokonError("Choose a TV from the configured TVs.");
  return ["-t", `=${tv}`];
}

// The variables that give a TV another address for one command. The list is the
// program's own: AddressVariables in core/internal/shared/config, and a test in
// core/internal/ci compares them.
export const addressVariables = [
  "LGTV_HOST",
  "SAMSUNGTV_HOST",
  "ANDROIDTV_HOST",
  "ROKUTV_HOST",
  "CAST_HOST",
  "CECTV_ADAPTER",
];

function environment(
  env: NodeJS.ProcessEnv,
  rimokonPath: string,
): NodeJS.ProcessEnv {
  const result = { ...env };
  // Raycast selection belongs to this extension. Do not inherit a one-off
  // shell command's selection or address override. Rimokon still reads the
  // user's own saved config and keeps its normal per-device policy.
  // Both environment namespaces are supported during the rename bridge.
  // Neither may silently override the room chosen in Raycast.
  for (const suffix of [
    "TV",
    "TV_KIND",
    "TV_HOST",
    "SPEAKER",
    "SONOS",
    "SCENE_TV",
    "SCENES",
    "SELF",
  ]) {
    delete result[`RIMOKON_${suffix}`];
    delete result[`BEAM_${suffix}`];
  }
  for (const name of addressVariables) delete result[name];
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

// The program's own words about a failure are in its log.
const why = "Run rimokon logs in Terminal to see why.";
const refusal = (exit: number) =>
  exit === 2
    ? `This TV can't do that, or it is no longer set up. ${why}`
    : `The TV or its speaker did not do it. ${why}`;

interface Request {
  args: string[];
  input?: string;
  failed?: string; // the sentence for a failure, where the TV's doesn't fit
}

export class RimokonClient {
  private readonly path: string;
  private readonly env: NodeJS.ProcessEnv;
  private readonly timeout: number;

  constructor(path: string, env = process.env, timeout = 120_000) {
    this.path = path;
    this.env = environment(env, path);
    this.timeout = timeout;
  }

  // ask runs the program for what it prints.
  private ask(args: string[], failed?: string) {
    return this.run({ args, failed }, "pipe");
  }

  // act runs it for what it does. Nobody reads its output then: Raycast unloads a
  // command some time after its window closes, and a program that prints to a
  // reader who is gone stops, in the middle of a scene.
  private async act(request: Request): Promise<void> {
    await this.run(request, "ignore");
  }

  private async run(
    { args, input, failed }: Request,
    output: "pipe" | "ignore",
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
        stdio: [input === undefined ? "ignore" : "pipe", output, output],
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
          finish(new RimokonError(failed ?? refusal(code), code));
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
    const { out } = await this.ask(
      ["tvs", "--json"],
      "Rimokon could not list your TVs. Run rimokon tvs in Terminal to see why.",
    );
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
    await this.act({ args: [...target(tv), on ? "on" : "off"] });
  }

  async volume(tv: string, value?: string): Promise<string> {
    const args = [...target(tv), "vol"];
    if (value !== undefined) {
      if (value !== "up" && value !== "down" && !level.test(value))
        throw new RimokonError("Volume must be a whole number from 0 to 100.");
      await this.act({ args: [...args, value] });
      return "";
    }
    const { out } = await this.ask(
      args,
      `The TV or its speaker did not say its volume. ${why}`,
    );
    const match =
      /^(?:volume:\s*)?((?:0|[1-9][0-9]?|100)|\?)(?:\s+\(muted\))?$/.exec(
        out.trim(),
      );
    if (!match || match[1] === "?")
      throw new RimokonError("Rimokon did not report a percentage volume.");
    return match[1] + (out.includes("(muted)") ? " (muted)" : "");
  }

  async mute(tv: string, on: boolean): Promise<void> {
    await this.act({ args: [...target(tv), on ? "mute" : "unmute"] });
  }

  async cast(tv: string, files: string[]): Promise<void> {
    const args = [...target(tv), "cast", "play", "--stdin"];
    if (!Array.isArray(files) || !files.length)
      throw new RimokonError("Choose a file to cast.");
    for (const file of files) {
      if (!isAbsolute(file) || /[\0\r\n]/.test(file))
        throw new RimokonError(
          "Choose an absolute file path without line breaks.",
        );
      if (!(await stat(file).catch(() => undefined))?.isFile())
        throw new RimokonError(
          "A selected file is missing or is not a regular file.",
        );
    }
    await this.act({
      args,
      input: files.join("\n") + "\n",
      failed: `The files were not cast. ${why}`,
    });
  }

  async scenes(): Promise<string[]> {
    // The completion API enumerates precisely the installed CLI's commands.
    // This avoids maintaining a stale list that might run a new command when
    // the user intended to run a scene of that same name.
    const noCommands =
      "Rimokon did not report its command list. Update Rimokon before running scenes.";
    const { out: topics } = await this.ask(["--complete", "help"], noCommands);
    const commands = new Set(topics.trim().split(/\s+/));
    if (
      !["help", "on", "off", "vol", "cast", "all", "config"].every((name) =>
        commands.has(name),
      )
    )
      throw new RimokonError(noCommands);
    const { out, err } = await this.ask(
      ["scenes"],
      "Rimokon could not list your scenes. Run rimokon scenes in Terminal to see why.",
    );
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
        "Choose an available scene whose name does not conflict with a Rimokon command.",
      );
    await this.act({
      args: [...args, scene],
      failed: `The scene did not finish. ${why}`,
    });
  }
}

export async function openRemote(
  open: (url: string, application: string) => Promise<void>,
): Promise<void> {
  try {
    await open("rimokon://remote", "tv.beam.Beam");
  } catch {
    throw new RimokonError(
      "Open or install Rimokon.app with Homebrew to use its native remote.",
    );
  }
}
