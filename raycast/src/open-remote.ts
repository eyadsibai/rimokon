import {
  Clipboard,
  Toast,
  closeMainWindow,
  open,
  showToast,
} from "@raycast/api";
import { openRemote } from "./rimokon";
import { homebrew, safeMessage } from "./ui";

export default async function Command() {
  try {
    await openRemote(open);
    await closeMainWindow();
  } catch (error) {
    await showToast({
      style: Toast.Style.Failure,
      title: "Could not open Rimokon Remote",
      message: safeMessage(error),
      primaryAction: {
        title: "Copy Homebrew Command",
        onAction: () => Clipboard.copy(homebrew),
      },
    });
  }
}
