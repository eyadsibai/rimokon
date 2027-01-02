# The Linux windows without Quickshell

**[Issue #162](https://github.com/eyadsibai/rimokon/issues/162) · 2 January 2027**

The Remote and the caster are QML files, and only Quickshell could run them. Ubuntu and Debian's stable release have no
package of Quickshell in their own archives. The [approved design](remote-controls.md) asked to try plain Qt 6 on Wayland
and X11, and to compare it with GTK, before another window is written. This page has that comparison, and how the windows
run on Qt alone now.

## Two small windows

Each has the arrows, OK and the volume, and says how the last key went. One is QML for Qt's own `qml` command. The other is
JavaScript for GTK 4 with libadwaita, run by GNOME's `gjs`. Both ran in containers with the system's own packages, on a
virtual Wayland screen (sway) and a virtual X11 screen (Xvfb with openbox). In each of the six runs, OK and Up were pressed
on the keyboard in both windows, and the simulated LG TV got all four keys.

![Six screens with the two windows side by side: Ubuntu 24.04, Debian 13 and Fedora 45, each on Wayland and on X11. The Qt window is on the left, the GTK window on the right, and both say that Up was done.](linux-without-quickshell/trials.png)

On Ubuntu 24.04 the Qt window has its light colours because Qt 6.4 doesn't say whether the desktop is dark.

| | Ubuntu 24.04 | Debian 13 (stable) | Fedora 45 | Ubuntu 26.04 |
| --- | --- | --- | --- | --- |
| Qt | 6.4.2 | 6.8.2 | 6.12.1 | 6.10.2 |
| GTK, libadwaita, gjs | 4.14.5, 1.5.0, 1.80.2 | 4.18.6, 1.7.6, 1.82.3 | 4.24.2, 1.10.0, 1.90.2 | 4.22.4, 1.9.1, 1.88.0 |
| Quickshell in its own archive | no | no (backports have it) | yes, 0.2.1 | no |
| Memory of the Qt window, Wayland and X11 | 133 and 105 MB | 138 and 113 MB | 63 and 61 MB | not run |
| Memory of the GTK window, Wayland and X11 | 46 and 84 MB | 48 and 85 MB | 56 and 119 MB | not run |

The memory is each program's share (PSS), with drawing in software, as the containers have no graphics card.

## What each needs installed

These are the packages that come new, without recommended ones, with their download and their size on the disk.

| On | Ubuntu 24.04 | Debian 13 | Fedora 45 | Ubuntu 26.04 |
| --- | --- | --- | --- | --- |
| A GNOME desktop: Qt | 34 (17 MB, 59 MB) | 37 (18 MB, 69 MB) | 40 (116 MB, 414 MB) | 46 (20 MB, 74 MB) |
| A GNOME desktop: GTK | none | none | none | none |
| A KDE desktop: Qt | 31 (16 MB, 59 MB) | 3 (less than 1 MB) | 33 (109 MB, 383 MB) | 2 (less than 1 MB) |
| A KDE desktop: GTK | 6 (10 MB, 33 MB) | 7 (12 MB, 40 MB) | 2 (8 MB, 23 MB) | 7 (13 MB, 48 MB) |
| No desktop: Qt | 130 (80 MB, 311 MB) | 144 (90 MB, 354 MB) | 202 (293 MB, 1037 MB) | 148 (98 MB, 371 MB) |
| No desktop: GTK | 145 (55 MB, 212 MB) | 147 (55 MB, 213 MB) | 134 (146 MB, 531 MB) | 187 (115 MB, 448 MB) |

- **Ubuntu and Debian**, for Qt: `qml-qt6 qml6-module-qtquick qml6-module-qtquick-window qml6-module-qtquick-controls
  qml6-module-qtquick-layouts qml6-module-qtquick-templates qml6-module-qtqml-workerscript qml6-module-qtwebsockets
  qt6-wayland`. For GTK: `gjs gir1.2-gtk-4.0 gir1.2-adw-1`. Ubuntu 24.04 has the command only as `/usr/lib/qt6/bin/qml`.
- **Fedora**, for Qt: `qt6-qtdeclarative-devel qt6-qtwebsockets-devel`. The `qml` command and the WebSocket module are only in
  these two, and they bring a compiler. For GTK: `gjs gtk4 libadwaita`.

`apt install` also takes the packages that Qt's own recommend, such as its theme for GNOME. Beside GNOME, Qt then brings
37 packages (19 MB to download) on Ubuntu 24.04, 42 (21 MB) on Debian 13 and 52 (23 MB) on Ubuntu 26.04. Beside KDE it's
34 (18 MB), 3 and 2.

## What of today's windows runs there

- **On plain Qt, all of it.** The windows are 36 files with about 6,500 lines. 11 of them use Quickshell itself: for programs,
  variables, files, its window type and the calls from another rimokon. Small types with the same names can stand in for
  those. Qt 6.4.2 lacks two more things that the windows used: which of two spaces grows first
  (`Layout.verticalStretchFactor`), and whether the desktop is set to light (`Qt.styleHints.colorScheme`).
- **On GTK, nothing.** It would be a second Remote and a second caster, with their Arabic texts, in another language, to keep
  like the first ones from then on.

## Decision

**Plain Qt, as the approved design expected.** GTK is smaller on GNOME and looks at home there, and it can start programs by
itself. That doesn't make up for writing and keeping both windows twice. Nothing in the trials speaks against Qt: it opened
and took keys on all three systems, on Wayland and X11, and it comes from each system's own archive.

Plain Qt is for Ubuntu and Debian. On Arch, Fedora, Omarchy and NixOS, Quickshell stays the way, as their archives have it.
On a Fedora desktop it brings 2 packages (2 MB, 7 MB), and Qt's developer packages bring 33 to 40.

## How it works

The windows are the same files on both. What only Quickshell has is in `apps/linux/plain`, as small types with the same
names: its window, a program to run, a file to read and follow, the variables, and the calls from another rimokon. Qt is
told to look there. Quickshell never does. A test reads which of these types the windows use, and fails when that folder
lacks one.

Qt's own command can't do these things by itself. So `rimokon remote --window` starts this same program once more, as
`rimokon-window`, and that one starts Qt and does them for the windows:

1. It opens a port with a random number that only this computer reaches, and puts a word of 32 characters into a file that
   only this user can read.
2. Qt is told the name of that file. The windows read the word there and connect with it, over a WebSocket. The word works
   once, and the port closes as soon as they're in. A website is refused, whatever word it has.
3. The windows ask for what they need: one of rimokon's own commands, a file, the variables. What they may run is a fixed
   list (`core/internal/qthost/allowed.go`), and they may write one file, which keeps the touchpad's speed.
4. When the last window closes, every program that they started ends, and then `rimokon-window`. When `rimokon-window` is
   stopped, the windows close.

One copy of the app runs at a time. A second `rimokon remote --window` has the first one show its window, over a socket in
the user's own runtime folder.

Each Qt is a little different, and the windows look and do the same on all of them:

- Qt says whether the desktop is light or dark only from 6.5 on, and on GNOME Debian 13's 6.8 still doesn't. There
  `rimokon-window` asks the desktop's portal, and tells the windows when it changes.
- Qt 6.4 can't say which of two spaces grows first, and leaves an open window as it is when its limits change. The windows
  and the small types do that themselves.
- Qt 6.4 crashed when a list on the window changed just before the window got another size. GNOME does that to a window that
  opens on a small screen, and the remote was gone as soon as it had opened. Now a list has the layouts around it look again
  at once.
- Qt 6.4 passes over some changes in an open window: a row that came into the caster lay on the next one. Now a window looks
  at its layouts again when it has opened, and each time one of its lists changes.
- Qt 6.4 also crashed now and then as a window closed, when its garbage collector took the window at the same time. Now the
  collector leaves a closed window alone.

If Qt ends by an error all the same, the desktop shows a notice and the log says how it ended.

The signs on the buttons come from a small font in the app's own folder, so nobody needs a Nerd Font.

## The real windows on the desktops

![Four remotes side by side: Ubuntu 24.04 with GNOME in light colours, Debian 13 with GNOME in dark ones, Ubuntu 24.04 with KDE in light ones and Debian 13 with KDE in dark ones. All of their keys have their signs.](linux-without-quickshell/windows.png)

They ran in containers with the window managers of GNOME and KDE themselves, on a virtual screen, with a simulated LG TV and
no Nerd Font.

| | Run by | Wayland | X11 |
| --- | --- | --- | --- |
| Ubuntu 24.04, GNOME 46 and KDE Plasma 5.27 | Qt 6.4.2 | tried | tried |
| Debian 13, GNOME 48 and KDE Plasma 6.3 | Qt 6.8.2 | tried | tried |
| Fedora 45, GNOME 51 and KDE Plasma 6.8 | Quickshell 0.2.1 | tried | there's no such session any more |

Each time the remote was there within a second. OK, the arrows and the volume were pressed on the keyboard, and the TV got
them. The caster opened beside the remote, and both followed the desktop from light to dark. Alt+F4 closed one after the
other, and nothing was left running. Only in Debian's KDE with X11 that key did nothing, as the container lacks the service
for KDE's shortcuts.

Arabic, KDE at one and a half times the size and a screen of 1366 by 768 were tried too. The remote wants a height of 780 and
fits itself to less. On that screen Ubuntu's KDE with Wayland still cuts its title bar.

The oldest Qt that the windows opened on is 6.2.4, in Ubuntu 22.04. There and on Debian 12 the remote, the caster and the
palette were only opened, without a desktop or a screen.

With both windows open on X11, Quickshell takes 79 MB on Arch. There Qt takes 84 MB and `rimokon-window` 8 MB. On Debian 13
it's 142 MB and 5 MB.

The app's tests ran on Ubuntu 24.04's own Qt in a container. CI is set up to run them there too, and to open both windows
from the built packages on Ubuntu 24.04, Debian and Fedora. When this page was written, those jobs hadn't run yet.

**Nobody has tried** the windows on plain Qt with a real graphics card, in a whole desktop session, on two screens, with a
touch screen or a screen reader, or with a real TV.
