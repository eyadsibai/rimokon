# The simulated Fire TV

A simulated Fire TV with "ADB Debugging" on, for testing Rimokon's Fire TV support ([#15](https://github.com/eyadsibai/rimokon/issues/15)) without one. It speaks the device's side of ADB over TCP, on a loopback address only. Nothing shipped uses it, and it never runs anything on this computer.

`Start(Options{})` is a Fire TV Stick with Fire OS 7 on port 5555. `Set` changes what it is (`fire_os` 5, 6, 7, 8 or 14, `kind` "stick" or "set"), how it is (`power`, `app`, `volume`, `playing`) and how it behaves (`prompt`, `debugging`, `slow_ms`, `breaks`, `leaves`, `missing`, `ignores`, `hold`). `State` gives all that, and what was done to it. `sim.go` has every name. What the TV was asked and doesn't know is in `State().Unknown`: a test wants that to be empty.

## Where its answers are from

It was written from the sources below, not from a real Fire TV. What only a real one can tell is in the last part.

- **ADB itself**: AOSP's [description of its protocol](https://android.googlesource.com/platform/packages/modules/adb/+/refs/heads/main/docs/dev/protocol.md), [adb.cpp](https://android.googlesource.com/platform/packages/modules/adb/+/refs/heads/main/adb.cpp) and [the shell protocol](https://android.googlesource.com/platform/packages/modules/adb/+/refs/heads/android13-gsi/shell_protocol.h). Android 5 has no `shell,v2` and gives `shell:` a terminal, so that its lines end with CR and LF ([services.c](https://android.googlesource.com/platform/system/core/+/refs/tags/android-5.1.1_r1/adb/services.c)).
- **"Allow USB debugging?"**: [adbd's authorization](https://android.googlesource.com/platform/system/core/+/refs/tags/android-9.0.0_r1/adb/adbd_auth.cpp) and [UsbDebuggingManager](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-9.0.0_r1/services/usb/java/com/android/server/usb/UsbDebuggingManager.java) of Android 9. The TV doesn't tell the computer that Cancel was chosen. An OK saves the key also when the computer has left. Only the first connection that asked is told ("allowed unsaid" is any other).
- **Which Android a Fire OS is**: Amazon's [Fire OS overview](https://developer.amazon.com/docs/fire-tv/fire-os-overview.html). The models are from its [table of devices](https://developer.amazon.com/docs/device-specs/device-specifications-comparison-table.html), and `amazon.hardware.fire_tv` from its page about [identifying a Fire TV](https://developer.amazon.com/docs/device-specs/identify-fire-tv-devices.html).
- **`dumpsys power`, `audio`, `activity activities` and `media_session`, `input`, `media volume`, `cmd media_session`, `cmd package query-activities`, `monkey`**: the code of AOSP 5.1, 7.1, 9, 11 and 14 that prints them. The apps, their activities and the numbers are made up, but for the packages' names.
- **The output that plays, with its code** (`Devices: hdmi(400)`), in `dumpsys audio` of Android 14: [AudioSystem.deviceSetToString](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-14.0.0_r1/media/java/android/media/AudioSystem.java). Before, it's the name alone.
- **That Android 14 can't be told a level over ADB**: `cmd media_session volume --set` answers as it did before and does nothing. It names the package `com.android.server.media`, which isn't installed, and [AppOpsService](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-14.0.0_r1/services/core/java/com/android/server/appop/AppOpsService.java) refuses such a one since Android 14. Google's TV emulator with Android 16 did the same when Rimokon was tried on it. A volume key still works, as [PhoneWindowManager](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-14.0.0_r1/services/core/java/com/android/server/policy/PhoneWindowManager.java) asks for the sound in its own name.
- **What HOME and the volume keys of a stick do to the TV it's plugged into** (HDMI-CEC): AOSP's `PhoneWindowManager` and `AudioService` of Android 9 and 11.
- **What ends the mute**: a level other than 0, volume up, and on a TV set from Android 7 on volume down too: AOSP's `AudioService` of Android 5.1, 7.1, 9 and 11.
- **That these commands work on real Fire TVs**: [python-androidtv](https://github.com/JeffLIrion/python-androidtv), which Home Assistant uses with them. `--pct-syskeys 0` is its too.
- **How it shows itself on a network**: Amazon's page about [DIAL](https://developer.amazon.com/docs/fire-tv/dial-integration.html) for the search, and [a report with one Fire TV's description](https://github.com/GuruProduction/GURUbyUnusLumen/issues/243) for the description's fields.

## What it doesn't have

It has no input to a command, no USB, no wireless debugging over TLS (it only says that it wants TLS), no file transfer, and no HDMI inputs. Its shell knows quotes, `;`, `&&`, `||`, `|`, `$?`, `echo`, `exit` and `grep` with `-E -F -i -o -q -v -m`. It refuses the rest.

A device with Vega OS (`vega`) is made up: a shell where none of Android's commands is there.

Only a real Fire TV can tell: what its own launcher is called and does, whether a set's speaker is called "speaker", how loud its steps are, whether it stays reachable while it sleeps (`leaves` is for either), and how long each command takes.

## Tests

```sh
go -C core test ./internal/sim/firetv
```

On Linux, with Android's platform-tools installed, this has the real `adb` program talk to the simulator, in the contract tests' own private network. It makes its own keys in a scratch folder, turns USB and mDNS off, and gives adb's server a listener that is already open. It was run with platform-tools 37.0.0p1.

```sh
RIMOKON_NO_DISCOVERY=1 RIMOKON_CONTRACT_STRICT=1 RIMOKON_TEST_OWN_NETWORK=1 RIMOKON_TEST_FIRETV_ADB_REAL=1 \
  go -C core test -count=1 -run TestActualADBWithFireTV -v ./internal/contract/firetv
```
