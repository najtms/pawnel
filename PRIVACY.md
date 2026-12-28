# Privacy

Pawnel has no account, no ads, no tracking and no server of its own.

## What goes to the internet

**From the tablet**

- **vaktija.ba** gets the number of the city you chose, to send its prayer times. When you open Settings, the tablet also loads the list of cities.
- **open-meteo.com** gets the coordinates of the city you chose, about every 15 minutes while Pawnel is open. This is the city from the list, not the tablet's own position. Pawnel never asks for your location.

Both services see your internet address, as every website does. Open-Meteo says that it deletes its log files after 90 days ([terms](https://open-meteo.com/en/terms)).

**From the PC**

- **discord.com**, only if you set up Discord: your own Discord app's Client ID and Client Secret, to sign in. Everything else goes through the Discord program on your PC.

The PC program contacts no other server. Links that you tap open in your browser.

## What goes between the tablet and the PC

This stays in your home network. The connection is encrypted, and only a paired tablet can use it.

- *PC to tablet:* the PC's name, the Discord state (muted, deafened, sharing), the song, artist and volume in Spotify, and the battery levels.
- *Tablet to PC:* the tablet's model name when you pair, and the buttons you tap.

Two short messages are not encrypted. A device in the same network that searches for Pawnel gets the PC's name. When the PC starts, it sends the network a signed message with the time, so the tablet can wake up.

## What is saved

- **On the PC:** the file `%APPDATA%\PCPanel\config.dat`, encrypted for your Windows user. It holds the pairing, the tablet's name and address, and your Discord app's ID, secret and sign-in. The technical log is only kept in memory.
- **On the tablet:** your settings, the prayer ticks, the pairing, downloaded prayer times and the last weather. It is in the app's private storage and is not part of Android backups.

## Calendar

Only if you tap "Connect calendar": Pawnel reads the events of the next days from the tablet's calendar and shows them. It can't change them. It doesn't save them, write them to a log or send them anywhere, not even to the PC.

## How to delete everything

1. On the PC: turn off "Start Pawnel with Windows" on the setup page, close Pawnel from its icon next to the clock, then delete `Pawnel.exe` and the folder `%APPDATA%\PCPanel`.
2. On the tablet: uninstall Pawnel.
3. If you used Discord: remove your app under Authorized Apps in Discord's settings, and delete it on Discord's developer page.
