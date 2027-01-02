import { Action, ActionPanel, Form, Icon } from "@raycast/api";
import { EmptyTVs, TVField, useRimokon, useRimokonAction } from "./ui";

export default function Command() {
  const data = useRimokon();
  const { run, busy } = useRimokonAction();
  if (data.loading) return <Form isLoading />;
  if (!data.client || !data.tvs.length) return <EmptyTVs {...data} />;
  const rimokon = data.client;
  return (
    <Form
      isLoading={busy}
      actions={
        <ActionPanel>
          <Action.SubmitForm
            title="Set Volume"
            icon={Icon.SpeakerUp}
            onSubmit={({ tv, level }: { tv: string; level: string }) =>
              run(
                "Setting volume",
                async () =>
                  `Volume set to ${await rimokon.setVolume(tv, level)}`,
              )
            }
          />
          <Action.SubmitForm
            title="Volume up"
            icon={Icon.SpeakerUp}
            onSubmit={({ tv }: { tv: string }) =>
              run("Raising volume", async () => {
                await rimokon.stepVolume(tv, "up");
                return "Volume raised";
              })
            }
          />
          <Action.SubmitForm
            title="Volume Down"
            icon={Icon.SpeakerDown}
            onSubmit={({ tv }: { tv: string }) =>
              run("Lowering volume", async () => {
                await rimokon.stepVolume(tv, "down");
                return "Volume lowered";
              })
            }
          />
          <Action.SubmitForm
            title="Mute"
            icon={Icon.SpeakerOff}
            onSubmit={({ tv }: { tv: string }) =>
              run("Muting", async () => {
                await rimokon.mute(tv, true);
                return "Muted";
              })
            }
          />
          <Action.SubmitForm
            title="Unmute"
            icon={Icon.Speaker}
            onSubmit={({ tv }: { tv: string }) =>
              run("Unmuting", async () => {
                await rimokon.mute(tv, false);
                return "Unmuted";
              })
            }
          />
          <Action.SubmitForm
            title="Read Current Volume"
            icon={Icon.Eye}
            onSubmit={({ tv }: { tv: string }) =>
              run(
                "Reading volume",
                async () => `Volume: ${await rimokon.volume(tv)}`,
              )
            }
          />
        </ActionPanel>
      }
    >
      <TVField tvs={data.tvs} value={data.tv} onChange={data.setTV} />
      <Form.TextField
        id="level"
        title="Volume"
        placeholder="0–100, or decibels such as -40 dB"
      />
      <Form.Description text="Volume goes to the TV or its linked speaker, as in Rimokon. A receiver that counts in decibels takes a level such as -40 dB. Open Actions for volume up, down, mute, and unmute." />
    </Form>
  );
}
