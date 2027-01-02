// A stand-in for @raycast/api, whose code is in Raycast alone. What it does is what
// https://developers.raycast.com/api-reference says of each part that the
// extension uses. How Raycast itself looks and answers, only a Mac can show.

// raycast is what the tests look at and set: what Raycast keeps and has shown.
export const raycast = {
  preferences: {},
  storage: new Map(), // LocalStorage: all that one command leaves for the next
  toasts: [],
  opened: [],
  copied: [],
  preferencesOpened: 0,
  windowClosed: 0,
  failOpen: false,
  changed: () => {}, // called after each change that a person would see
};

const shown = (name) => {
  const part = () => {
    throw new Error(`${name} is drawn by Raycast, not called`);
  };
  part.shown = name;
  return part;
};
const withItems = (name) =>
  Object.assign(shown(name), {
    Item: shown(`${name}.Item`),
    Section: shown(`${name}.Section`),
  });

export const List = Object.assign(withItems("List"), {
  EmptyView: shown("List.EmptyView"),
  Dropdown: withItems("List.Dropdown"),
});
export const Form = Object.assign(shown("Form"), {
  Dropdown: withItems("Form.Dropdown"),
  TextField: shown("Form.TextField"),
  FilePicker: shown("Form.FilePicker"),
  Description: shown("Form.Description"),
});
export const ActionPanel = Object.assign(shown("ActionPanel"), {
  Section: shown("ActionPanel.Section"),
});
export const Action = Object.assign(shown("Action"), {
  SubmitForm: shown("Action.SubmitForm"),
  CopyToClipboard: shown("Action.CopyToClipboard"),
  OpenInBrowser: shown("Action.OpenInBrowser"),
});

export const Clipboard = {
  copy: async (content) => void raycast.copied.push(content),
};

// Every name is an icon here. The type check knows the real ones.
export const Icon = new Proxy({}, { get: (_, name) => String(name) });

export const LocalStorage = {
  getItem: async (key) => raycast.storage.get(key),
  setItem: async (key, value) => void raycast.storage.set(key, value),
};

export const getPreferenceValues = () => raycast.preferences;
export async function openExtensionPreferences() {
  raycast.preferencesOpened++;
}

// A toast is changed by setting its properties, also after it's shown.
export async function showToast(options) {
  const toast = new Proxy(
    { ...options },
    {
      set(target, name, value) {
        target[name] = value;
        raycast.changed();
        return true;
      },
    },
  );
  raycast.toasts.push(toast);
  raycast.changed();
  return toast;
}
export const Toast = {
  Style: { Animated: "ANIMATED", Success: "SUCCESS", Failure: "FAILURE" },
};

export async function open(target, application) {
  if (raycast.failOpen) throw new Error("no application for a private path");
  raycast.opened.push([target, application]);
}
export async function closeMainWindow() {
  raycast.windowClosed++;
}
