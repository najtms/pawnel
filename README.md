<p align="center"><img src="docs/images/pawnel-logo.svg" width="96" alt="Pawnel logo: a white cat face on a dark tile"></p>

<h1 align="center">Pawnel</h1>

![Pawnel in use: rain behind the clock, two pixel cats, and the Mute button](docs/images/pawnel-demo.gif)

![The main screen of Pawnel](docs/images/1-main.png)

*All pictures and videos here were made in a browser with example data. [Watch the 31-second video](docs/images/pawnel-demo.mp4).*

> **Tested on:** Pawnel was made for one desk and is tested mainly on one Samsung Galaxy Tab A9 with one Windows 10 PC. Other tablets and PCs may work, but are mostly untested. If something looks wrong on yours, please open an issue and name your device.

Pawnel turns an Android tablet into a quiet companion screen for your Windows PC. It stands next to your monitor and shows the time, weather, prayer times, music and battery levels at a glance. You can also mute Discord, control Spotify and open apps on the PC with one tap.

It has two parts: an app on the tablet and a small program next to the clock on the PC. They talk directly over your home network, with an encrypted connection. There is no Pawnel account and no Pawnel server. The tablet's screen sleeps and wakes with the PC.

## What it does

- **Clock and weather:** a large clock, the date, the temperature and the current week. The weather is drawn behind the clock: sun, moon, clouds, fog, rain, snow and lightning.
- **Prayer times:** the time left until the next prayer, five ticks for the day, a reminder 30 minutes before and an optional sound. Prayer names are in Bosnian.
- **Discord:** Mute and Deafen show the real state. In a voice room you see its name and who is in it, and the picture of whoever speaks grows. Tap it for the list and to leave. Share starts screen sharing (experimental).
- **Spotify:** song and artist, previous, play or pause, next and volume. No Spotify login needed.
- **Apps:** open Discord, Steam, Spotify, Claude or VS Code on the PC. You choose which buttons to show.
- **Batteries:** for the HyperX Cloud III Wireless headset and the HyperX Pulsefire Haste 2 Wireless mouse.
- **Focus timer:** work for 25 or 50 minutes, then take a break.
- **Days and reminders:** holidays in Bosnia and Herzegovina and, if you connect it, events from the tablet's calendar.
- **Night mode:** warmer, darker colors at the hours you choose.
- **Two pixel cats:** they visit, play, sleep, and work while the focus timer runs. You can turn them off.
- **Experimental mode:** NVIDIA clips, Discord calls and voice commands. Off until you turn it on, see [below](#experimental-mode).
- **Without the PC or internet:** the clock keeps running, and downloaded prayer times stay on the tablet.

| Prayer reminder | Thunderstorm and both cats |
|---|---|
| ![A green reminder: Time to pray Ikindija](docs/images/2-prayer.png) | ![Rain and dark clouds behind the clock, with two pixel cats](docs/images/3-storm-cats.png) |
| **Night mode** | **Settings** |
| ![The main screen in warm, dark colors](docs/images/6-night.png) | ![The settings on the tablet](docs/images/4-settings.png) |

## What you need

- A PC with Windows 10 or later, 64-bit.
- An Android tablet with Android 8 or later, used in landscape.
- Both in the same home network.
- A city from vaktija.ba's list. Pawnel offers only these cities, for prayer times and for weather. The list has 118 places: 107 in Bosnia and Herzegovina, and 11 in the Sandžak region of Serbia and Montenegro.

Devices other than the ones named above are mostly untested.

## Install

Download `Pawnel-pc-2.0.exe` and `Pawnel-tablet-2.0.apk` from the [latest release](https://github.com/najtms/pawnel/releases/latest).

### 1. On the PC

1. Put `Pawnel-pc-2.0.exe` in a folder where it can stay, and start it.
2. Windows may show "Windows protected your PC", because the program is not signed with a paid certificate. If you trust the download, choose **More info**, then **Run anyway**. Smart App Control in Windows 11 can block it completely.
3. If Windows Firewall asks, allow Pawnel for **private networks**. The tablet needs this to reach the PC.
4. The setup page opens in your browser and shows an 8-digit code. You can open it again from the cat icon next to the clock.

### 2. On the tablet

1. Open `Pawnel-tablet-2.0.apk`. Android asks you to allow installing apps from your browser or file manager.
2. Open Pawnel, choose your PC and type the code. If the PC isn't listed, type the address from the setup page.
3. Choose your city in the settings, for prayer times and weather.
4. Under **Wake up with the PC**, tap **Allow**. Then set the tablet's own screen timeout to 30 seconds.

### 3. Discord (optional)

Discord needs an app of your own. It is free, and the setup page shows the same steps.

1. Open [Discord's developer page](https://discord.com/developers/applications) and click **New Application**. Any name works.
2. Open **OAuth2**. Under **Redirects**, add `http://127.0.0.1` and save.
3. Copy the **Client ID** and **Client Secret** to Pawnel's setup page and click **Connect Discord**.
4. Click **Authorize** in Discord.

Never send your Client Secret to anyone.

<details>
<summary>Picture of the setup page (the code, address and ID are invented)</summary>

![The setup page on the PC](docs/images/5-pc-setup.png)

</details>

### Update from 1.9

Update both parts. Close Pawnel from its icon next to the clock and start the new program; the pairing and Discord stay. If you use **Start Pawnel with Windows**, turn it off and on again. Install the new app over the old one. If the tablet can't find the PC afterwards, check that Windows Firewall allows the new file.

### Check your download

In PowerShell, run this in the download folder and compare the result with `SHA256SUMS.txt` from the release:

```powershell
Get-FileHash Pawnel-*
```

## Experimental mode

Turn it on in the setup page on the PC, under **4. Experimental**. These features were tested with only one PC and one tablet, and an update of Discord or the NVIDIA App can break them.

- **NVIDIA clips:** a Clip button on the tablet saves the last minutes with Instant Replay. It is green when Instant Replay is on and red when it is off; then a tap turns it on. It needs the NVIDIA App (checked with version 11.0.9.603).
- **Discord calls:** when someone calls, the tablet shows who it is, with Answer and Decline. This has not been tested with a real call yet. The buttons are found by their English names.
- **Voice commands:** say "Jarvis" and *clip this*, *mute me*, *unmute me*, *deafen me*, *undeafen me*, *share screen* or *stop sharing*. In English only.

Voice commands need one more download: unpack `Pawnel-voice-2.0.zip` from the [latest release](https://github.com/najtms/pawnel/releases/latest) and put the folder `voice` next to the Pawnel program. Speech is recognized on your PC, without the internet, and is never saved. The microphone is in use all the time while this is on.

## Limits

- Prayer times and weather are only available for the cities in vaktija.ba's list.
- Battery levels work only with the two HyperX devices named above.
- Screen sharing is experimental. A Discord update may break it. Choosing the screen by itself needs Discord in English, and it picks the first screen.
- One PC works with one tablet at a time.

## Privacy

- No account, no ads, no tracking and no Pawnel server.
- The tablet contacts vaktija.ba and Open-Meteo. If you set up Discord, the PC contacts Discord, and the tablet loads profile pictures from it.
- Calendar events never leave the tablet.
- Voice commands are off until you turn them on. Sound never leaves the PC and is never saved.

More in [PRIVACY.md](PRIVACY.md).

| Port | Used for |
|---|---|
| 47620 TCP and UDP, on the PC | the encrypted connection, and finding the PC |
| 47621 TCP, on the PC | the setup page, which only this PC can open |
| 47622 UDP, on the tablet | waking the tablet when the PC starts |

Windows Firewall asks because the tablet connects to the PC on port 47620.

## Remove Pawnel

1. On the setup page, turn off **Start Pawnel with Windows**.
2. Close Pawnel from its icon next to the clock. Delete the program and the folder `%APPDATA%\PCPanel`. The folder has this name because PC Panel was Pawnel's earlier name.
3. Uninstall Pawnel on the tablet.
4. If you used Discord, remove your app under **Authorized Apps** in Discord's settings.

## Build it yourself

**PC program:** you need [Go](https://go.dev) 1.27 or later.

```sh
cd pc
go build -trimpath -ldflags "-s -w -H windowsgui" -o ../Pawnel.exe .
```

**Tablet app:** you need JDK 17 or later, Python 3 and the Android SDK (platform 34 and build-tools). Set the four variables explained at the top of [`android/build.sh`](android/build.sh), then run:

```sh
bash android/build.sh
```

An app you build yourself is signed with another key. It can't update the downloaded one, so uninstall that first.

## Credits and license

- Prayer times come from [vaktija.ba](https://vaktija.ba). If you run this service and want something changed or removed, please open an issue.
- [Weather data by Open-Meteo.com](https://open-meteo.com/), under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Pawnel rounds the numbers.
- Voice commands: [Vosk](https://alphacephei.com/vosk) by Alpha Cephei, under the Apache License 2.0.
- Font: [Manrope](https://github.com/googlefonts/manrope), under the SIL Open Font License 1.1.
- Battery commands were found with the help of [hyper2-tray](https://github.com/uzumakiprime/hyper2-tray), [HyperHeadset](https://github.com/LennardKittner/HyperHeadset) and [HyperXWM](https://github.com/Medprj/HyperXWM). No code was copied from them.

All notices are in [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md). Pawnel is free software under [GPL-3.0](LICENSE): you may use, change and share it, but a changed version that you share must come with its source.

## Disclaimer

Pawnel is a free hobby project. It is not made, approved or supported by Discord, Spotify, Valve (Steam), Anthropic (Claude), Microsoft (Windows, Visual Studio Code), NVIDIA, HP (HyperX), Samsung, Google, Open-Meteo or vaktija.ba. All names and trademarks belong to their owners and are used only to say what Pawnel works with.

Pawnel is tested mainly on one tablet and one PC. It comes without any warranty, and you use it at your own risk.

Prayer times may be late, missing or wrong if the tablet has no connection. Please check them with your local Islamic community. Do not rely on the weather display for safety.

Battery readings use commands found by the community, not by HyperX. Pawnel only asks for the battery level, charging and whether the device is on. It changes no device settings.
