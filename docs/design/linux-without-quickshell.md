# The Linux windows without Quickshell

**[Issue #162](https://github.com/eyadsibai/rimokon/issues/162) · 2 January 2027**

The Remote and the caster are QML files that Quickshell runs. Ubuntu and Debian's stable release have no package of
Quickshell in their own archives. The [approved design](remote-controls.md) asks to try plain Qt 6 on Wayland and X11, and
to compare it with GTK, before another window is written. This page has that comparison.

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
