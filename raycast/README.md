# Rimokon

Turn your TV on or off, set its volume, play video files on it and run scenes, from Raycast. The commands run [Rimokon](https://github.com/eyadsibai/rimokon), a program on your Mac that controls TVs and speakers on your network.

**This extension is not in the Raycast Store yet.** You can [load it from the source](https://github.com/eyadsibai/rimokon/blob/main/CONTRIBUTING.md#the-raycast-extension). Its tests use simulated TVs and a stand-in for Raycast. It has not been tried in Raycast on a Mac.

## Set up

1. Install Rimokon 0.14 or later with [Homebrew](https://brew.sh). Run this in Terminal:

   ```sh
   brew install --cask eyadsibai/tap/rimokon
   ```

   It brings the program and the Rimokon app. Only **Open Remote** needs the app. For the program alone, run `brew install eyadsibai/tap/rimokon`.

2. Turn your TV on, then add it to Rimokon:

   ```sh
   rimokon setup
   ```

3. Open one of the commands in Raycast.

The extension looks for `rimokon` in `~/.local/bin`, `/opt/homebrew/bin` and `/usr/local/bin`. If yours is somewhere else, set its full path in the extension's preferences.

## Commands

- **Turn TV on** and **Turn TV off** do that to the TV you choose.
- **TV Volume** sets a volume from 0 to 100, raises or lowers it, mutes, unmutes, or says what it is. If a speaker is linked to the TV, it is the speaker's volume. A receiver that counts in decibels takes a level such as -40 dB. Some Android TVs can't reach every level. Then you see the one that the TV got to. A [volume limit](https://github.com/eyadsibai/rimokon/blob/main/docs/configuration.md#volume-limits) that you set in Rimokon counts here too.
- **Cast File** plays one or more video files on the TV you choose. A saved `RIMOKON_CAST_HOST` in Rimokon's settings decides where they play, also when you choose another TV here.
- **Run Scene** runs a [scene](https://github.com/eyadsibai/rimokon/blob/main/docs/using-beam.md#scenes), a list of Rimokon commands. The selected TV is used for lines that don't name a TV. Cast controls use the current player, and a saved `RIMOKON_CAST_HOST` decides where `cast play` goes. The scene's name can have letters, digits, `_` and `-`, and can't be the name of a Rimokon command.
- **Switch TV** chooses the TV that these commands select first. The TV that `rimokon` and the Rimokon app use stays the same.
- **Open Remote** opens the remote window of the Rimokon app. You choose the TV there.

Opening a command tells your TV nothing. Only its actions do, one at a time. An action that was started goes on when you close Raycast.

## When something fails

The extension says what you can do. It never shows the program's own words, because they can have names, file paths and links in them. Run `rimokon logs` in Terminal to read them, and `rimokon doctor` to check your setup.

If a command works in Terminal but not in Raycast, open **System Settings**, **Privacy & Security**. From macOS 15 on, Raycast needs your permission there, under **Local Network**, before `rimokon` can reach your TV from Raycast. **Cast File** may also need permission for the folder that your file is in, such as Downloads.

The extension collects nothing and sends nothing to anyone. It only runs `rimokon` on your Mac.
