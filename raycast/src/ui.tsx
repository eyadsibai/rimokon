import {
  Action,
  ActionPanel,
  Form,
  Icon,
  List,
  LocalStorage,
  Toast,
  getPreferenceValues,
  openExtensionPreferences,
  showToast,
} from "@raycast/api";
import { useEffect, useRef, useState } from "react";
import {
  NotInstalled,
  RimokonClient,
  RimokonError,
  findRimokon,
  selectedTV,
  type TV,
} from "./rimokon";

export const selectionKey = "selected-tv";

// what installs the program and its app
export const homebrew = "brew install --cask eyadsibai/tap/rimokon";

export function safeMessage(error: unknown): string {
  return error instanceof RimokonError
    ? error.message
    : "Rimokon could not complete the request. Check your Rimokon installation.";
}

export function useRimokon(loadScenes = false) {
  const [client, setClient] = useState<RimokonClient>();
  const [tvs, setTVs] = useState<TV[]>([]);
  const [tv, setTV] = useState("");
  const [scenes, setScenes] = useState<string[]>([]);
  const [error, setError] = useState("");
  const [missing, setMissing] = useState(false);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let active = true;
    async function load() {
      try {
        const preferences = getPreferenceValues<{ rimokonPath?: string }>();
        const rimokon = new RimokonClient(
          await findRimokon(preferences.rimokonPath),
        );
        const [devices, saved] = await Promise.all([
          rimokon.tvs(),
          LocalStorage.getItem<string>(selectionKey),
        ]);
        const availableScenes = loadScenes ? await rimokon.scenes() : [];
        if (!active) return;
        setClient(rimokon);
        setTVs(devices);
        setTV(selectedTV(devices, saved));
        setScenes(availableScenes);
      } catch (e) {
        if (!active) return;
        setError(safeMessage(e));
        setMissing(e instanceof NotInstalled);
      } finally {
        if (active) setLoading(false);
      }
    }
    void load();
    return () => {
      active = false;
    };
  }, [loadScenes]);
  return { client, tvs, tv, setTV, scenes, error, missing, loading };
}

// One command at a time, even if Return is pressed again while a toast is
// updating. A failed or interrupted command is never retried automatically.
export function useRimokonAction() {
  const inFlight = useRef(false);
  const [busy, setBusy] = useState(false);
  async function run(title: string, perform: () => Promise<string>) {
    if (inFlight.current) return;
    inFlight.current = true;
    setBusy(true);
    let toast: Toast | undefined;
    try {
      toast = await showToast({ title, style: Toast.Style.Animated });
      const result = await perform();
      toast.style = Toast.Style.Success;
      toast.title = result;
    } catch (error) {
      const failure = {
        style: Toast.Style.Failure,
        title: `${title} failed`,
        message: safeMessage(error),
      };
      if (toast) Object.assign(toast, failure);
      else await showToast(failure);
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  }
  return { run, busy };
}

export function tvTitle(tv: TV): string {
  return tv.name.replace(/_/g, " ").replace(/\b\w/g, (c) => c.toUpperCase());
}

export function orderedTVs(tvs: TV[], selected: string): TV[] {
  return [...tvs].sort(
    (a, b) => Number(b.name === selected) - Number(a.name === selected),
  );
}

// EmptyTVs is what a command shows before it knows the TVs, and what to do when it
// finds none.
export function EmptyTVs({
  loading,
  error,
  missing,
  placeholder = "Choose a TV",
}: {
  loading: boolean;
  error: string;
  missing: boolean;
  placeholder?: string;
}) {
  if (loading) return <List isLoading searchBarPlaceholder={placeholder} />;
  const title = missing ? "Rimokon isn't installed" : "Rimokon unavailable";
  return (
    <List searchBarPlaceholder={placeholder}>
      <List.EmptyView
        title={error ? title : "No TVs configured"}
        description={
          error || "Run rimokon setup in Terminal, then reopen this command."
        }
        icon={Icon.Monitor}
        actions={
          <ActionPanel>
            {missing && (
              <Action.CopyToClipboard
                title="Copy Homebrew Command"
                content={homebrew}
              />
            )}
            {missing && (
              <Action.OpenInBrowser
                title="Open Installation Guide"
                url="https://github.com/eyadsibai/rimokon#install"
              />
            )}
            {!error && (
              <Action.CopyToClipboard
                title="Copy Setup Command"
                content="rimokon setup"
              />
            )}
            <Action
              title="Open Extension Preferences"
              icon={Icon.Gear}
              onAction={openExtensionPreferences}
            />
          </ActionPanel>
        }
      />
    </List>
  );
}

export function TVField({
  tvs,
  value,
  onChange,
}: {
  tvs: TV[];
  value: string;
  onChange: (value: string) => void;
}) {
  return (
    <Form.Dropdown id="tv" title="TV" value={value} onChange={onChange}>
      <Form.Dropdown.Item value="" title="Choose a TV" />
      {orderedTVs(tvs, value).map((tv) => (
        <Form.Dropdown.Item
          key={tv.name}
          value={tv.name}
          title={tvTitle(tv)}
          icon={Icon.Monitor}
        />
      ))}
    </Form.Dropdown>
  );
}

export function TVFilter({
  tvs,
  value,
  onChange,
}: {
  tvs: TV[];
  value: string;
  onChange: (value: string) => void;
}) {
  return (
    <List.Dropdown tooltip="Choose a TV" value={value} onChange={onChange}>
      <List.Dropdown.Item value="" title="Choose a TV" />
      {orderedTVs(tvs, value).map((tv) => (
        <List.Dropdown.Item
          key={tv.name}
          value={tv.name}
          title={tvTitle(tv)}
          icon={Icon.Monitor}
        />
      ))}
    </List.Dropdown>
  );
}

export function PowerCommand({ on }: { on: boolean }) {
  const data = useRimokon();
  const { run, busy } = useRimokonAction();
  if (!data.client || !data.tvs.length) return <EmptyTVs {...data} />;
  const rimokon = data.client;
  const word = on ? "on" : "off";
  return (
    <List isLoading={busy} searchBarPlaceholder="Choose a TV">
      {orderedTVs(data.tvs, data.tv).map((tv) => (
        <List.Item
          key={tv.name}
          title={tvTitle(tv)}
          subtitle={tv.kind}
          icon={Icon.Monitor}
          accessories={tv.name === data.tv ? [{ text: "Selected" }] : []}
          actions={
            <ActionPanel>
              <Action
                title={on ? "Turn TV on" : "Turn TV off"}
                icon={Icon.Power}
                onAction={() =>
                  run(`Turning ${tvTitle(tv)} ${word}`, async () => {
                    await rimokon.power(tv.name, on);
                    return `${tvTitle(tv)}: power ${word} requested`;
                  })
                }
              />
            </ActionPanel>
          }
        />
      ))}
    </List>
  );
}
