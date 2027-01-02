import { readFileSync } from "node:fs";
import { registerHooks } from "node:module";
import { fileURLToPath } from "node:url";
import ts from "typescript";
import { raycast } from "./raycast.mjs";
import { draw } from "./react.mjs";

// The command files as they are, loaded as Raycast loads them: TSX made into
// JavaScript, and @raycast/api and react given by what runs them, here the
// stand-ins. ?launch=N makes each launch load the files anew, as Raycast does, so
// one command leaves the next nothing but LocalStorage.
const sources = new URL("../src/", import.meta.url).href;
const given = {
  "@raycast/api": new URL("raycast.mjs", import.meta.url).href,
  react: new URL("react.mjs", import.meta.url).href,
};

registerHooks({
  resolve(name, context, next) {
    const from = context.parentURL;
    if (!from?.startsWith(sources)) return next(name, context);
    if (given[name]) return { url: given[name], shortCircuit: true };
    if (!name.startsWith("./")) return next(name, context);
    const file = ts.sys.fileExists(fileURLToPath(new URL(`${name}.tsx`, from)))
      ? `${name}.tsx`
      : `${name}.ts`;
    return {
      url: new URL(file, from).href + new URL(from).search,
      shortCircuit: true,
    };
  },
  load(url, context, next) {
    if (!url.startsWith(sources) || !url.includes("?launch="))
      return next(url, context);
    const { outputText } = ts.transpileModule(
      readFileSync(fileURLToPath(url.split("?")[0]), "utf8"),
      {
        compilerOptions: {
          jsx: ts.JsxEmit.ReactJSX,
          module: ts.ModuleKind.ESNext,
          target: ts.ScriptTarget.ES2022,
        },
      },
    );
    return { format: "module", source: outputText, shortCircuit: true };
  },
});

let launches = 0;
async function load(command, type) {
  const url = new URL(`${command}.${type}`, sources);
  return (await import(`${url.href}?launch=${++launches}`)).default;
}

// run runs a command that shows nothing of its own ("no-view" in the manifest).
export async function run(command) {
  const action = await load(command, "ts");
  await action();
}

// launch opens a command that has a view: what's on the screen, and what a person
// does with it. Items, actions and fields go by the words that the person reads.
export async function launch(command) {
  const type = await load(command, "tsx");
  const typed = new Map(); // in the fields that the command leaves to Raycast
  let sought = ""; // in a list's search bar
  const waiting = new Set();
  const look = () => {
    for (const wait of waiting) wait();
  };
  let tree;
  const close = draw(
    { $$typeof: Symbol.for("react.transitional.element"), type },
    (drawn) => {
      tree = drawn;
      look();
    },
  );
  raycast.changed = look;

  const within = (parts, name) =>
    parts.flatMap((part) =>
      part.shown === name ? [part] : within(part.children ?? [], name),
    );
  const named = (parts, title) => {
    const found = parts.find((part) => part.title === title);
    if (found) return found;
    const there = parts.map((part) => `"${part.title}"`).join(", ");
    throw new Error(`"${title}" isn't on the screen, only ${there}`);
  };
  const items = () =>
    within(tree.children, "List.Item").filter((item) =>
      item.title.toLowerCase().includes(sought.toLowerCase()),
    );
  // what a list without an item to show says: the command's words, or Raycast's own
  const empty = () =>
    tree.shown !== "List" || items().length || (tree.isLoading && !sought)
      ? undefined
      : (within(tree.children, "List.EmptyView")[0] ?? { title: "No Results" });
  const actions = (item) => {
    const list = () => (item ? named(items(), item) : (items()[0] ?? empty()));
    return (tree.shown === "Form" ? tree : list()).actions.children;
  };
  const fields = () => tree.children.filter((part) => part.id);
  // (these two do what they say by themselves)
  const ready = {
    "Action.CopyToClipboard": ({ content }) => raycast.copied.push(content),
    "Action.OpenInBrowser": ({ url }) => raycast.opened.push([url]),
  };
  const choices = (dropdown) =>
    within(dropdown.children, `${dropdown.shown}.Item`);

  const value = (field) =>
    field.value ??
    typed.get(field.id) ??
    (field.shown === "Form.FilePicker" ? [] : "");
  const act = (action) =>
    action.shown === "Action.SubmitForm"
      ? action.onSubmit(
          Object.fromEntries(fields().map((field) => [field.id, value(field)])),
        )
      : (ready[action.shown] ?? action.onAction)(action);

  const screen = {
    close,
    actions,
    get loading() {
      return tree.isLoading;
    },
    // view is what stays the same while a command finds out what to show
    get view() {
      return [tree.shown, tree.searchBarPlaceholder];
    },
    get fields() {
      return fields();
    },
    get items() {
      return items().map((item) => ({
        title: item.title,
        marks: (item.accessories ?? []).map((mark) => mark.text),
      }));
    },
    get empty() {
      return empty();
    },
    // until waits for what a person waits for, looking at each thing that's shown.
    async until(seen) {
      if (seen()) return screen;
      let wait;
      const shows = new Promise((resolve, reject) => {
        const deadline = setTimeout(
          () =>
            reject(
              new Error(`It never came: ${seen}\n${JSON.stringify(tree)}`),
            ),
          10_000,
        );
        wait = () => {
          if (!seen()) return;
          clearTimeout(deadline);
          resolve(screen);
        };
      });
      waiting.add(wait);
      return shows.finally(() => waiting.delete(wait));
    },
    loaded: () => screen.until(() => !tree.isLoading),
    // press picks an action by its name, and pressReturn the first one (in a form
    // that takes Command and Return). Both give back what the command does, for a
    // test that waits for its end.
    press: (title, item) => act(named(actions(item), title)),
    pressReturn: (item) => act(actions(item)[0]),
    // fill types in a field, or picks as many files as its picker lets a person
    fill(title, to) {
      const field = named(fields(), title);
      if (field.allowMultipleSelection === false && to.length > 1)
        throw new Error(`"${title}" takes one file`);
      typed.set(field.id, to);
    },
    search: (text) => {
      sought = text;
    },
    // the TV is picked in a form's own field, or in a list beside the search bar
    get tv() {
      const field = screen.tvField;
      return choices(field).find((c) => c.value === field.value)?.title;
    },
    get tvField() {
      return tree.searchBarAccessory ?? named(fields(), "TV");
    },
    async pickTV(title) {
      const field = screen.tvField;
      field.onChange(named(choices(field), title).value);
      return screen.until(() => screen.tv === title);
    },
  };
  return screen;
}

// start gives Raycast nothing to remember, and the program to run.
export function start(path) {
  Object.assign(raycast, {
    preferences: { rimokonPath: path },
    storage: new Map(),
    toasts: [],
    opened: [],
    copied: [],
    preferencesOpened: 0,
    windowClosed: 0,
    failOpen: false,
    changed: () => {},
  });
}
