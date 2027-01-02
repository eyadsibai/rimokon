# More TV brands (#761)

**Nothing here was tried on a real TV, and no driver is written.** This page says which TV brands Rimokon could control next, what each one still needs, and what has to stay out. It comes from public pages, read on 2 January 2027. Do you have one of these TVs? Then [one command](../../CONTRIBUTING.md#a-tv-that-rimokon-cant-control-yet), which only reads, helps most.

## Can it be added, and what is missing?

The best candidates come first.

| TV | Can it be added? | What is missing |
|---|---|---|
| **[Vizio](#vizio-2016-and-newer)**, 2016 and newer | **Yes.** Several open programs control it. Vizio itself doesn't say how | A tester |
| **[LG from before webOS](#lg-from-before-webos-2012-and-2013)**, 2012 and 2013 | **Yes.** LG describes it itself. The network can't turn it on | A tester |
| **[Panasonic without a PIN](#panasonic-without-a-pin-about-2011-to-2017)**, about 2011 to 2017 | **Yes.** Several open programs control it. The network can turn on only some sets | A tester |
| **[Philips that asks for no code](#philips-that-asks-for-no-code)**, 2011, and some from 2018 on | **Yes**, for the keys and the volume. It opens no apps | A tester |
| **[Sony without Android TV](#sony-without-android-tv-2013-to-2015)**, 2013 to 2015 | **Yes.** Sony describes it itself. Few sets need it | A tester |
| **[Panasonic with a PIN](#panasonic-with-a-pin-about-2018-to-2023)**, about 2018 to 2023 | **Only a part:** volume, mute and turning on. The rest needs a secret out of Panasonic's app | A tester |
| **[Philips that asks for a code](#philips-that-asks-for-a-code)**, and Titan OS | **Not now.** The known way needs a key, and no page says where it came from | The origin of that key |
| **[Hisense with VIDAA](#hisense-with-vidaa)** | **Not now.** The known way needs a certificate and a key out of Hisense's app | Hisense's description of its own way for other programs |

A set with Android TV, Google TV, Roku or Fire TV works already, whatever its brand. (Fire TV means Amazon's Fire OS, and was tried on a simulator only.) That covers most Sony sets from about 2015 on, and many from Philips and Hisense. Some of the sets in the table may take casts today. `rimokon discover` then lists them as `dlna` or `chromecast`.

## What to do first

1. **Ask for testers.** No driver starts without a TV to try it on. One answer from a real set also settles much of what is unsure below.
2. **Then Vizio,** once it has a tester. It brings the most: a whole brand, still sold, for which Rimokon has no remote today. Open programs have controlled these sets since 2017, and a driver needs only a code that the TV shows.
3. **Then LG from 2012 and 2013,** or LG first if its tester comes first. It is the safest to build, because LG describes the messages itself. It brings less, since the sets are old and the network can't turn them on.

The others follow in the order of the table, as testers come. Each one gets a simulator first, then a driver as in [the driver guide](../../core/DRIVERS.md), in a pull request of its own.

## What could work

This is what the sources say, not what we tested. "Not known" means that no page we read says it. No page shows a way to read which title an app plays.

| TV | Turn on | Turn off | Exact volume | Keys | Inputs | Open apps | Type text | It can tell |
|---|---|---|---|---|---|---|---|---|
| Vizio | In Quick Start Mode | Yes | Yes | Yes | Yes | Yes | Plain English letters | Power, volume, input, app |
| LG, 2012 and 2013 | No | Yes | Over DLNA | Yes, and a pointer | Only the TV's own list | Yes | Yes | Volume, channel |
| Panasonic without a PIN | Some sets | Yes | Yes | Yes | HDMI keys | Yes | Not known | Power, volume, app |
| Philips, 2011 | No | Yes | Yes | Yes | Yes | No | No | Volume, input, channel |
| Philips from 2018, no code | Some sets | Yes | Yes | Yes | No | No | Not known | Volume, channel |
| Sony, 2013 to 2015 | Yes | Yes | Yes | Yes | HDMI by number | Yes | While its keyboard is open | Power, volume, input |
| Panasonic with a PIN | Yes | No | Yes | No | Not known | No | No | Volume |
| Hisense, without its secrets | Some sets | No | Over DLNA | No | No | Some | No | Volume |

**DLNA** is the standard over which many TVs take videos and have their volume set. Rimokon speaks it already. **Wake-on-LAN**, below, is a small packet that wakes a sleeping device if its settings allow that.

## What stays out

Rimokon uses no secret that was taken out of a maker's app. It isn't ours to hand out, an update can end it on any day, and makers such as Panasonic and Vizio forbid taking their software apart. So these stay out:

- Hisense's certificate with its private key, and the fixed texts that its TVs want for the login.
- The fixed part that Panasonic's PIN pairing needs.
- The fixed key that signs the pairing with a Philips set. Nobody says where it came from, so we treat it the same way.

Some open programs contain these. That gives us no right to them. Their values aren't on this page on purpose. Please don't post them in an issue either.

## Vizio, 2016 and newer

- **Which sets.** Vizio TVs with SmartCast, [from 2016 on](https://www.home-assistant.io/integrations/vizio/). The system is called [Vizio OS](https://www.vizio.com/en/vizio-os/where-to-find) now. Some onn TVs have it too. We found no report about one.
- **Way in.** JSON messages over HTTPS on port 7345. Firmware older than 4.0 [uses port 9000](https://github.com/exiva/Vizio_SmartCast_API). The TV's certificate carries another name, so a driver has to remember the one that it saw when pairing.
- **Pairing.** The TV shows a code of four digits, and you type it in. The TV then gives the program a key with [no known end date](https://github.com/raman325/vizaio). You can take it back on the TV, in the menu [System > Mobile Devices](https://cdn.vizio.com/user-manual/PDF/2022/TV/2022_V-Series_UM_EN.pdf).
- **Turning on.** A new set is in Eco Mode, and [can't be turned on then](https://www.home-assistant.io/integrations/vizio/). The owner has to choose Quick Start Mode. Some sets also want [Wake-on-LAN](https://github.com/heathbar/vizio-smart-cast).
- **Take care with the volume.** The known way to set a level writes into the TV's settings. Its description [warns](https://github.com/exiva/Vizio_SmartCast_API) that a wrong value there might break a set for good. So a driver starts with the volume keys. It writes a level only once a tester agrees, and only a whole number from 0 to 100.
- **Who describes it.** The community. Vizio says nothing for or against it, and [its terms](https://www.vizio.com/en/terms) only forbid taking its software apart. [The fullest description](https://github.com/exiva/Vizio_SmartCast_API) has no licence, so we use its facts and not its text. [vizaio](https://github.com/raman325/vizaio) and [vizio-smart-cast](https://github.com/heathbar/vizio-smart-cast) have open licences. [pyvizio](https://github.com/raman325/pyvizio) says MIT on GitHub and GPL 3.0 [on PyPI](https://pypi.org/project/pyvizio/), so we copy nothing from it.
- **Clean to build?** Yes. But part of what vizaio knows, such as the newer addresses for the volume, [came out of Vizio's app](https://raw.githubusercontent.com/raman325/vizaio/main/docs/android-app-findings.md). A driver leaves that part out.
- **Not sure.** Some new sets [want a Walmart account](https://www.privacyguides.org/news/2026/03/27/vizio-tvs-will-now-require-a-walmart-account/). Whether they answer before the owner signs in isn't known. An update can also change things. After one in 2026, Home Assistant [lost the volume](https://community.home-assistant.io/t/ha-vizio-smartcast-integration-volume-entities-disappeared/1020698) of an M65Q6-L4 until September.
- **First test.** Does the set answer, on which port, and with which version?

## LG from before webOS, 2012 and 2013

- **Which sets.** Those with NetCast 3.0 (2012) and 4.0 (2013). LG's description [covers only these](https://webostv.developer.lge.com/assets/netcast/NetCast-UDAP.pdf). The set's answer tells which it is: one set of 2013 says `NC4.0`. NetCast 4.5, on some sets [of 2014 and 2015](https://webostv.developer.lge.com/more/netcast/platform-specifications), works in part: one owner could pair and turn the set off, but [volume down raised the volume](https://community.openhab.org/t/lgtv1-no-pairing-key/58289). Sets of 2011 need other messages, which [only forums describe](https://community.home-assistant.io/t/workaround-lg-tv-remote/188).
- **Way in.** XML messages over plain HTTP. LG calls them UDAP 2.0. Its examples and [one real set of 2013](https://github.com/viniciusdsandrade/lan-remote-mac/blob/HEAD/PROTOCOLO.md) use port 8080, and the set's own description names the port.
- **Pairing.** The TV shows a key of six digits, and you type it in. [The key stays the same](https://webostv.developer.lge.com/assets/netcast/NetCast-UDAP.pdf), so you do it once.
- **Turning on.** [Not over the network](https://github.com/dvcrn/homebridge-lg-netcast#turning-on-the-tv), and not by Wake-on-LAN. Through the HDMI cable (HDMI-CEC) it can work.
- **Volume.** The keys raise and lower it, and the set tells the level. To set a level, LG's own program library [uses DLNA](https://raw.githubusercontent.com/ConnectSDK/Connect-SDK-Android-Core/master/src/com/connectsdk/service/NetcastTVService.java).
- **Who describes it.** LG, on [76 pages](https://webostv.developer.lge.com/assets/netcast/NetCast-UDAP.pdf). The text [may not be copied](https://webostv.developer.lge.com/assets/netcast/NetCast-Copyright.pdf), so we use its facts. LG's library, [Connect SDK](https://github.com/ConnectSDK/Connect-SDK-Android-Core), has the Apache 2.0 licence.
- **Clean to build?** Yes.
- **How Rimokon tells them from a webOS TV.** By how the set's DLNA player describes itself, which it does without pairing. [A set of 2013](https://forum.serviio.org/viewtopic.php?f=12&t=13444) and [one of 2014](https://github.com/jellyfin/jellyfin-plugin-dlna/issues/194) say `LG NetCast 4.0 DMRplus`. [One of 2012](https://www.universalmediaserver.com/forum/viewtopic.php?t=5808) and [one of 2011](https://forum.serviio.org/viewtopic.php?t=5510) say `UPnP Media Renderer 1.0`. A TV with webOS says `LG WebOSTV DMRplus`, [whatever its owner calls it](https://github.com/jellyfin/jellyfin/issues/9917). So `rimokon discover` lists the older ones as `dlna`, and setup saves them as TVs to cast to.
- **One trap.** A network search in LG's own way [puts a window on the TV](https://github.com/viniciusdsandrade/lan-remote-mac/blob/HEAD/PROTOCOLO.md) each time. So Rimokon has to keep to the DLNA search that it does today.
- **First test.** Which NetCast version is it, and does the set answer on port 8080?

## Panasonic without a PIN, about 2011 to 2017

- **Which sets.** Panasonic's phone app [names sets of 2011 to 2018](https://apps.apple.com/us/app/id1435893441), and those from about 2018 on [want a PIN](https://github.com/florianholzapfel/panasonic-viera/pull/10). Don't go by the year, but by the set's own list of actions. If it names `X_GetEncryptSessionId`, the set [wants a PIN](https://raw.githubusercontent.com/florianholzapfel/panasonic-viera/master/panasonic_viera/remote_control.py).
- **Way in.** SOAP, which is XML over HTTP, [on port 55000](https://raw.githubusercontent.com/florianholzapfel/panasonic-viera/master/panasonic_viera/constants.py).
- **Pairing.** None. The owner switches on [TV Remote in the TV's Network menu](https://av.jpn.support.panasonic.com/support/global/cs/tv/vremote2/android/index.html). Then everybody on the home network can control the set.
- **Turning on.** Some sets only. Home Assistant [names six](https://www.home-assistant.io/integrations/panasonic_viera/) that can't. One key turns a set on and off, so a driver first has to ask which of the two it is.
- **Inputs.** There are keys for HDMI. A TX-55EZ950E of 2017 also has a newer service, PAC, that [lists the inputs and picks one](https://github.com/home-assistant/core/pull/183266).
- **Who describes it.** The community. We found no public document by Panasonic for home TVs. The volume follows [an open standard](https://openconnectivity.org/wp-content/uploads/2015/11/UPnP-av-RenderingControl-v1-Service.pdf). [panasonic-viera](https://github.com/florianholzapfel/panasonic-viera) and [pyviera](https://github.com/c3n/pyviera) have the MIT licence. The licence of Panasonic's app [forbids taking apart](https://av.jpn.support.panasonic.com/support/global/cs/tv/vremote2/android/agreement.html) the app, and also the data that it exchanges with a TV. So we leave the app alone and use what these projects publish.
- **Clean to build?** Yes, no secret is needed.
- **Not sure.** Whether text can be typed, and which sets have PAC.
- **First test.** Does the set's list of actions name `X_GetEncryptSessionId`?

## Philips that asks for no code

- **Which sets.** There are two groups. One is sets of 2011, [from xxPFL5xx6 to xxPFL9xx6](https://jointspace.sourceforge.net/). The other is some sets from 2018 on with Philips' own system, Saphi. Owners report [a 50PUS6804 and a 55OLED754](https://community.home-assistant.io/t/philips-smart-tvs-also-with-saphi-os/160118). Other Saphi sets do want a code, so only the set's answer tells.
- **Way in.** JSON messages over HTTP on port 1925. Philips calls it JointSpace.
- **Pairing.** None. On a set of 2011, the owner first types 5646877223 on the remote while watching TV, once. [Philips published that number](https://jointspace.sourceforge.net/) to switch JointSpace on.
- **Turning on.** Not on a set of 2011. With Saphi only on some, and not simply: [a 58-inch set](https://github.com/home-assistant/core/issues/198722) needs a setting, a Wake-on-LAN packet, and then the Standby key.
- **Inputs and apps.** With Saphi, [neither can be chosen](https://www.home-assistant.io/integrations/philips_js/). A set of 2011 can change its input, and has no apps.
- **Who describes it.** For the sets of 2011 [Philips does](https://jointspace.sourceforge.net/projectdata/documentation/jasonApi/1/doc/API.html), under a BSD licence. For Saphi the community does. [pylips](https://github.com/eslavnov/pylips) and [ha-philipsjs](https://github.com/danielperna84/ha-philipsjs) have the MIT licence. philips_android_tv has the GPL 2.0 licence, so we copy nothing from it.
- **Clean to build?** Yes, no secret is needed. Part of the newer description [was learned by listening](https://raw.githubusercontent.com/eslavnov/pylips/master/docs/Home.md) to what Philips' own app says to a TV.
- **First test.** Is the answer's `pairing_type` the word `none`?

## Sony without Android TV, 2013 to 2015

- **Which sets.** By Home Assistant's page, [almost all Sony sets from 2013 on](https://www.home-assistant.io/integrations/braviatv/) can be controlled this way. Most from about 2015 on have Android TV or Google TV. Rimokon controls those already, and lists them as `androidtv`. So this is for the sets before them. Sets from 2016 on without Android TV may not have it at all.
- **Way in.** JSON messages over HTTP [on port 80](https://pro-bravia.sony.net/remote-display-control/rest-api/guide/). There is also [Simple IP control](https://pro-bravia.sony.net/remote-display-control/simple-ip-control/) on port 20060. It has no login, so everybody on the home network can use it. Some new sets in Europe [take only HTTPS](https://pro-bravia.sony.net/setup/device-settings/red-da/).
- **Pairing.** You make up a key, and type it into the TV's settings and into Rimokon. A KDL-42W653A of 2013 [has no such setting](https://community.home-assistant.io/t/sony-bravia-tv-component-with-pre-shared-key/30698?page=10) and shows a code instead. Only [the community](https://raw.githubusercontent.com/breunigs/bravia-auth-and-remote/master/auth_cookie_examples/auth.sh) describes that.
- **Turning on.** Yes, while the set sleeps lightly and its Remote start is on. From a deep sleep it needs [Wake-on-LAN first](https://pro-bravia.sony.net/remote-display-control/rest-api/guide/).
- **Who describes it.** Sony, [for its professional displays](https://pro-bravia.sony.net/remote-display-control/rest-api/reference/). [A paper of 2014](https://loxwiki.atlassian.net/wiki/download/attachments/1560905219/Steuerungsprotokoll_1.pdf?api=v2) says that the sets of that year have both ways. Sony's text [may not be copied](https://pro-bravia.sony.net/terms-of-use). [pybravia](https://github.com/Drafteed/pybravia) has the MIT licence.
- **Clean to build?** Yes.
- **Not sure.** How much of what Sony describes for its displays a home set of these years can do.
- **First test.** Does the set tell its model and version? [No key is needed](https://pro-bravia.sony.net/remote-display-control/rest-api/reference/) for that.

## Panasonic with a PIN, about 2018 to 2023

- **Which sets.** Those with Panasonic's own system, from [the FZ series](https://github.com/florianholzapfel/panasonic-viera/pull/10) on. In 2023 only [the MZ2000, MZ980 and MX950](https://www.whathifi.com/advice/panasonic-2023-tv-lineup) are named with it. Newer sets have Fire TV, Google TV or another system.
- **What stays out.** The TV shows a PIN, and the answer is encrypted with a fixed part [out of Panasonic's phone app](https://github.com/florianholzapfel/panasonic-viera/issues/9). So keys, apps and turning off stay out.
- **What is left.** The volume [works without the PIN](https://discourse.nodered.org/t/control-panasonic-tv-with-node-red/12923?page=2). Turning on does too, by Wake-on-LAN, when the owner [allows it in the TV's settings](https://help.na.panasonic.com/wp-content/uploads/2023/02/TC55FZ1000_55FZ950_65FZ1000_65FZ950_EHELP_ENG.pdf).
- **It needs no driver of its own.** Its volume is the DLNA volume. If `rimokon discover` lists the set as `dlna`, Rimokon may set it today. Only turning on would be new. That is [a later step](#a-later-step).
- **Not sure.** A TX-65HZ1000 of 2020 [says that it has PAC](https://community.openhab.org/t/panasonictv-oh3/108124?page=5), the newer service above. If that answers without a PIN, inputs and turning off could work as well.
- **First test.** Do `VR_PAC` and `VR_WOL` stand in the set's description?

## Philips that asks for a code

- **Which sets.** Owners report [a 43PUS7607](https://community.home-assistant.io/t/philips-smart-tvs-also-with-saphi-os/160118?page=4), [a 65PML9008](https://github.com/home-assistant/core/issues/100682) and [a 24PHS6050 with Titan OS](https://github.com/home-assistant/core/issues/199811). All Philips Ambilight sets [of 2026](https://heise.de/-11223309) have Titan OS, which isn't Android TV.
- **What stays out.** The TV shows a code of four digits, and the program signs its answer with a fixed key. The key is [the same in every program](https://github.com/thomas-lebeau/resideo/pull/122).
- **Another way.** One set with Titan OS, a 55PML9019, also takes [messages on port 8883](https://github.com/bedirhanyildirim/philips-titan-os-55pml9019-remote). That way needs a code from the screen, and by its notes no fixed key. It was worked out from the official app, and it is known from that one set. On a 70PUS8108 of 2023 [the port was closed](https://github.com/abbguslof/philips-titanos-tools/blob/main/docs/research/index.md).
- **What would change this.** A page or a person that can show where the key came from, or a description by Philips.

## Hisense with VIDAA

- **Which sets.** Those with VIDAA, [now called V](https://news.xbox.com/en-us/2026/01/05/xbox-bring-cloud-gaming-select-hisense-homeos-powered-smart-tvs/) or Home OS. In the USA [most Hisense sets](https://www.choose.tv/us/news/hisense-up-to-8-years-of-updates-for-vidaa-os-hit-or-marketing-trick_ASN) have another system. Those with Google TV or Roku work already.
- **What stays out.** Sets from 2022 on, and some of 2020, take commands on port 36669 only from a program that shows [a certificate out of Hisense's phone app](https://raw.githubusercontent.com/stevene1919/vidaa/main/docs/certificates.md). Older sets want [one fixed login](https://github.com/Krazy998/mqtt-hisensetv) instead. That is listed [as a security hole](https://www.vulncheck.com/advisories/hisense-vidaa-smart-tv-mqtt-broker-authentication-bypass), so an update may close it.
- **Hisense's own way.** Newer sets have a service for other makers' programs, called VIOT. [The manual of a U9](https://www.hisense.com.my/wp-content/uploads/2025/07/B_92707_9655_U901_EUAUCO_E-Manual_pdf_large_UK-eng_20250416.pdf) says that it can change the volume and the input, send keys, open apps and tell the power state. It needs [VIDAA 9 or later](https://help.chowmain.software/portal/en/kb/articles/control4-hisense-vidaa-smart-tv-which-models), and the owner switches it on in the TV's menu. Hisense doesn't publish the messages. [A petition](https://www.openpetition.de/petition/online/add-a-documented-secure-mqtt-api-to-vidaa-os-hisense-tvs) of April 2026 asks for them.
- **What is left without a secret.** Wake-on-LAN on some sets, the volume [over DLNA](https://www.vulncheck.com/advisories/hisense-vidaa-smart-tv-upnp-dlna-missing-authentication), and [opening some apps](https://www.vulncheck.com/advisories/hisense-vidaa-smart-tv-dial-service-unauthenticated-access) the way a phone does when it casts.
- **What would change this.** Hisense describes VIOT, and allows an open program to use it.

## Decisions for the owner

1. **Which brand first?** Recommended: Vizio, unless only an owner of another brand answers.
2. **Ask Hisense for the description of VIOT?** This is open. Nothing is built without that description.

## A later step

Wake-on-LAN for every TV that is set up as `dlna`. It would turn on Panasonic sets with a PIN and some Hisense sets, without a driver for either. It gets an issue of its own once a tester has such a set.

## How this was checked

The research read public pages only. A second check compared its 185 claims with their pages. 163 held. The others are corrected here, left out, or marked as not sure. For this page every linked page was opened once more. The commands for testers were run against a stand-in on a computer, whose answers were made up. No maker was asked, and nothing was sent to any TV.
