# The simulated Fire TV

A simulated Fire TV's ADB service, for testing Rimokon's Fire TV support ([#15](https://github.com/eyadsibai/rimokon/issues/15)) without one. It speaks the device's side of ADB over TCP, on a loopback address only. Nothing shipped uses it.

`Start(Options{})` listens on a free port. The simulator sends an RSA challenge. It accepts a new public key only when pairing is allowed and the connection that waits for it is still there and quiet. It keeps the key only after it has sent its reply, and every later connection has to sign a new challenge with it. `SetPairingAllowed` says whether the prompt is accepted, and `State` gives what was done to the TV and how many keys it knows.

It has both ADB versions (with checksums, and with optional ones), the streams `shell:`, `shell,v2,raw:` and `exec:` without input, a limit on the size of a packet, and flow control for each stream. Its sources are [AOSP's ADB transport](https://android.googlesource.com/platform/packages/modules/adb/+/refs/heads/main/adb.cpp), [the services of a device](https://android.googlesource.com/platform/packages/modules/adb/+/refs/heads/main/docs/dev/services.md) and [the shell protocol](https://android.googlesource.com/platform/packages/modules/adb/+/refs/heads/android13-gsi/shell_protocol.h).

It knows these commands: `getprop`, `dumpsys power`, `dumpsys activity activities`, `dumpsys window windows`, `dumpsys audio`, `input keyevent`, `input text`, `pm list packages -3`, `pm path`, `cmd package query-activities`, `monkey`, `am start` (a component, or a YouTube link), `am force-stop` and `screencap -p`. It reads plain words and the quotes that Rimokon uses. It never runs anything on this computer, and refuses every other command and service. The picture is made in memory and needs several packets. It has no input to a command, no USB, no wireless debugging over TLS, no file transfer and no discovery.

The names of the packages, the focus, the volume range and the status words are assumptions until they are checked on a real Fire TV.

Run the wire tests in the sealed contract harness:

```sh
RIMOKON_NO_DISCOVERY=1 RIMOKON_CONTRACT_STRICT=1 RIMOKON_TEST_OWN_NETWORK=1 \
  go -C core test -race -count=1 ./internal/contract/firetv
```

On Linux, with Android's platform-tools installed, `RIMOKON_TEST_FIRETV_ADB_REAL=1` also has the real `adb` program talk to the simulator. It runs only in the harness's own private network. It makes its own keys in a scratch folder, turns USB and mDNS off, and gives adb's server a listener that is already open. It was run with platform-tools 37.0.0p1.
