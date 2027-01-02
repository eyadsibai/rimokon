<!-- The page of github.com/eyadsibai/omarchy-rimokon-plugin. Each release of Rimokon fills that repository
     from this one: the widget, this page, its pictures and the license (.github/workflows/plugin-mirror.yml). -->

# Rimokon on the Omarchy bar

Turn your TV on, set its volume and see what it plays, from the bar of [Omarchy](https://omarchy.org).
Open a full remote for it, play your own videos on it, or use it as a second screen.
It talks straight to the TVs and speakers on your network: no account and no cloud.

<p align="center">
  <img src="preview.png" width="375" alt="The panel under its icon on the bar. The living room TV is on and plays a video from this computer. Below are the volume of its soundbar, Use as display, Move to, and two buttons: Remote and Cast">
  <img src="preview-light.png" width="375" alt="The same panel in a light theme">
</p>

This is the bar widget of [Rimokon](https://github.com/eyadsibai/rimokon), a free, open source program for Linux and macOS.

## Install

```sh
omarchy plugin add https://github.com/eyadsibai/omarchy-rimokon-plugin --enable
```

A TV icon comes to the bar. Click it, and the panel takes you through the rest:

1. **Install Rimokon** opens a terminal and installs the program itself, `rimokon-bin` from the AUR.
2. **Set up** looks for compatible TVs and speakers on your network, and pairs the ones you pick. Turn the TV on first. If it isn't in the list, give its address: `rimokon setup <address>`.

Do you have Rimokon already? Then run `rimokon omarchy install`. It adds this widget, and if you like a TV menu, keys for the TV, and a place for the remote's window. It shows what it would change, and asks first.

## Use it

| On the icon | |
|---|---|
| Click | Opens the panel |
| Scroll | Changes the volume |
| Middle-click | Mutes, and unmutes |
| Right-click | Asks the TV how it is now |

Click the name at the top of the panel for another TV or speaker. All of the panel works from the keyboard too: the arrow keys go through it, Enter presses what's lit, P turns the TV on or off, and M, + and − are for the sound.

[The guide](https://github.com/eyadsibai/rimokon/blob/main/docs/omarchy-and-mac.md#on-the-omarchy-bar) has every key, the widget's settings, and how to bind your own keys to it.

## What you need

- **Omarchy** 4.6 or newer.
- **Rimokon** 0.14 or newer. The widget does everything through its `rimokon` command, and shows how to get it while it's missing.
- **A TV or speaker that Rimokon knows:** LG, Samsung, Android TV and Google TV, Amazon Fire TV, Roku, Chromecast, most other TVs that take DLNA, and a TV on an HDMI cable with a CEC adapter. Speakers and receivers from Sonos, Denon, Marantz and Yamaha. [What works with which](https://github.com/eyadsibai/rimokon#will-it-work-with-my-tv)
- **Only for the TV as a second screen:** Sunshine on this computer and Moonlight on the TV. [How to set it up](https://github.com/eyadsibai/rimokon/blob/main/docs/wireless-screen.md)

## Update

Rimokon comes with your system's updates, and each release of it has a widget that goes with it. When there's a newer one, the panel's last row says so: press **Update** there, or run:

```sh
rimokon omarchy install
```

By hand, that's `omarchy plugin update eyad.rimokon` and then `omarchy restart shell`. Without the second one, the bar goes on with the old widget.

## Remove

```sh
rimokon omarchy remove
```

That takes away the widget, and the menu, keys and window rules if you had them. For the widget alone, run `omarchy plugin remove eyad.rimokon`. Rimokon itself stays until you remove its package (`yay -R rimokon-bin`), and your settings stay in `~/.config/rimokon`.

## What it runs

Omarchy's plugins can do anything that you can, so it's fair to ask what this one does. It runs `rimokon`, and Omarchy's own commands for a terminal, a notification and the volume's display. It asks `rimokon` how the TV is every 30 seconds (you can change that), every 5 while the panel is open, and not at all while the screen is locked. It also keeps `rimokon mpris` running, so that your media keys reach the TV; a setting switches that off. The widget itself connects to nothing, and sends nothing about you anywhere. **Install Rimokon** and **Set up** open a terminal, where you see what they do.

<h2 dir="rtl" lang="ar">بالعربية</h2>

<div dir="rtl" lang="ar">

شغّل تلفازك واضبط صوته واعرف ما يعرضه من شريط Omarchy. وافتح منه جهاز تحكم كاملًا، أو شغّل مقاطعك على التلفاز، أو استخدمه شاشة إضافية. يتصل ريموكون مباشرة بأجهزة التلفاز والسماعات على شبكتك، بلا حساب وبلا خدمة سحابية.

للتثبيت، نفّذ أول أمر في هذه الصفحة، ثم انقر أيقونة التلفاز في الشريط. زر **ثبّت ريموكون** يثبّت البرنامج نفسه، وزر **ابدأ الإعداد** يبحث عن أجهزة التلفاز والسماعات على شبكتك ويقرن ما تختاره منها. وإن كان ريموكون مثبّتًا لديك، فنفّذ <code dir="ltr">rimokon omarchy install</code>.

تظهر اللوحة بالعربية، من اليمين إلى اليسار، عندما تكون العربية لغة Omarchy.

</div>

<p align="center">
  <img src="preview-arabic.png" width="375" alt="The panel in Arabic, laid out from right to left">
</p>

## Questions, faults and changes

Please write them [in Rimokon's repository](https://github.com/eyadsibai/rimokon/issues). This one is filled by itself with each release, so a change made here would be lost.

MIT, see [LICENSE](LICENSE).
