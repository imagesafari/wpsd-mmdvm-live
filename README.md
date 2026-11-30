# wpsd-mmdvm-live

> **Note:** this is 100% vibecoded. It works great for me, but your mileage may
> vary. Proceed accordingly.

> [!WARNING]
> **Back up your hotspot before you install this.** The installer runs as root on
> your hotspot. Read [Before you install](#before-you-install) first.

A fast, read-only live view for [WPSD](https://wpsd.radio/) hotspots: who is on the air, recent calls,
and the state of your links, updated the moment something happens.

It is a single small program, called `mmdvm-live` once installed. It runs beside
the WPSD dashboard and does not
replace or change it. Keep using WPSD to change settings, and use this page to
watch traffic.

<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/desktop-dark.png"><img src="docs/screenshots/desktop-light.png" alt="mmdvm-live in a desktop browser: calls on the air, links, and the last-heard list" width="74%"></picture>
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/phone-dark.png"><img src="docs/screenshots/phone-light.png" alt="mmdvm-live on a phone" width="20.4%"></picture>
</p>

<p align="center"><sub>Desktop and phone. The screenshots use placeholder callsigns and names.</sub></p>

## Why

On a small Pi, such as a Pi Zero 2 W, the WPSD dashboard can take several seconds
to load. Many of its panels refresh every second, and each refresh starts several
programs on the Pi. With one dashboard tab open, the Pi spends a lot of its time
just drawing the dashboard.

mmdvm-live reads the hotspot's log files as they grow and sends changes to your
browser only when something happens. It never starts another program.

## Performance

Both dashboards ran on the same hotspot, a Raspberry Pi Zero 2 W, and were measured
one at a time with nothing else connected. Lower is better everywhere.

<picture><source media="(prefers-color-scheme: dark)" srcset="docs/bench/compare-dark.svg"><img src="docs/bench/compare-light.svg" alt="Bar chart, WPSD vs mmdvm-live: last-heard list shows in 3.53 s vs 0.23 s; extra CPU with a tab open 32.8% of the Pi vs within noise; first load 444 KB vs 26 KB; 161 vs 1 requests per minute; 71 MB vs 11 MB of memory" width="100%"></picture>

The chart below shows the CPU numbers in context. The Pi does about 4% of work
anyway, running the hotspot. One open WPSD tab takes that to 37%. With one
mmdvm-live tab open it stays at about 4%: the difference is smaller than the
baseline's own variation.

<picture><source media="(prefers-color-scheme: dark)" srcset="docs/bench/phases-dark.svg"><img src="docs/bench/phases-light.svg" alt="Column chart of whole-Pi CPU in four 3-minute phases: no tab 4.0%, one WPSD tab 36.9%, no tab 4.1%, one mmdvm-live tab 3.9%" width="100%"></picture>

### The numbers

Measured on a Raspberry Pi Zero 2 W Rev 1.0 (Raspbian GNU/Linux 13 (trixie), aarch64): 180 s per phase, 5 cold loads of each page.

| | WPSD dashboard | mmdvm-live |
|---|---|---|
| Time until the last-heard list shows on a cold load: median (range) | 3534 ms (2296–4430) | 226 ms (220–255) |
| Data downloaded for that first load | 444 KB | 26 KB |
| Requests for that first load | 22 | 7 |
| Time to build the page, measured on the Pi itself (median) | 1357 ms for `/` | 5 ms for `/api/status` |
| Extra CPU on the Pi while one tab is open (% of the whole Pi, all cores) | +32.8% | within noise (-0.2%) |
| Extra CPU in the dashboard's own services while one tab is open (% of one core) | +124.8% (nginx + PHP) | within noise (+0.2%) |
| CPU of the dashboard's services with no tab of ours open (% of one core) | 0.0% | 0.3% |
| Memory of the dashboard's service processes | 71 MB (nginx + PHP) | 11 MB |
| Requests per minute from one open tab | 161 | 1 |
| Data per minute to one open tab | 550 KB | 71.5 KB |

Baseline with no tab of ours open: 4.0% and 4.1% of the whole Pi (before and after the WPSD phase).

Measured with mmdvm-live v0.2.0 on 30 Nov 2026. The run checked, before it started,
before the second baseline and after the last phase, that no other browser had
either dashboard open.

What the rows mean:

- **Time until the last-heard list shows** is from the request for the page until
  the list has rows on screen, in a real browser (Chromium) with an empty cache. It
  includes the hotspot's Wi-Fi, which was weak (about -76 dBm).
- **Time to build the page** is measured with `curl` on the Pi itself, so it leaves
  the network out. WPSD's `/` is only the page frame; its panels arrive in further
  requests.
- **Extra CPU** is the CPU used while one tab was open, minus the CPU used with no
  tab open. The baseline was taken before and after the WPSD phase, to show that
  nothing else changed.
- **CPU in the dashboard's own services** comes from systemd's accounting for the
  `nginx` and `php-fpm` services (or `mmdvm-live`). It includes every program those
  services start, so WPSD's shell commands are counted too.
- mmdvm-live keeps one connection open and pushes each update over it. The run
  counted about 1 other request a minute. The data it sends is mostly the system
  line (temperature, CPU and memory), refreshed every 5 seconds while someone is
  watching, and the call details in each update.

One open WPSD tab kept more than one of the Pi's four cores busy. On our hotspot,
with a WPSD tab left open in a browser, PHP had used 16.8 hours of CPU time in 13.8
hours of uptime. If your Pi feels slow, close the WPSD tabs you are not using.

The raw results are in [`bench/results/`](bench/results/): v0.2.0, and the earlier
v0.1.0 run for comparison. To measure your own
hotspot, see [Run the benchmark](#run-the-benchmark).

## What it shows

- **Now:** a card at the top that always says what the radio is doing, in words
  as well as colour:
  - **▼ Receiving** when a radio near the hotspot is keyed up on RF.
  - **▲ Transmitting** when the hotspot is sending network audio out over RF.
  - **◷ Standby** after a call, while MMDVMHost listens for that mode only, with a
    countdown. The hang times come from your own `/etc/mmdvmhost`.
  - **● Listening** on all modes, with the last call dimmed below.
  - **✕ Offline** when the modem is closed.

  The mode is shown large, with the DMR timeslot. The card also shows the caller's
  flag, name, city, state and country, the target and talkgroup name, and, after
  the call, its duration, packet loss, BER and signal. While you are keyed up, it
  shows the last caller before you, so you know who you are answering.
- **Modes:** each enabled mode shows whether it is listening, receiving,
  transmitting, in standby, not listening (another mode holds the radio), or paused
  in WPSD.
- **Links:** DMR network logins (for example BrandMeister), XLX, D-Star, YSF and P25.
  A link that drops shows as down.
- **Last heard:** the same rows as the WPSD last-heard table: time, mode, flag,
  callsign and name, target and talkgroup name, RF or network, duration, packet
  loss, BER and signal strength.
- **System:** host name, hotspot time, Pi model, temperature in °F and °C, CPU,
  load, memory and uptime.

The browser tab's title and icon change while someone is on the air, so you can
see activity from another tab. The page works on phones and follows your device's
light or dark setting. If the connection to the hotspot drops, a banner says so.

## Requirements

- A hotspot that runs **[WPSD](https://wpsd.radio/)**. It was built and tested on
  WPSD on a Raspberry Pi Zero 2 W (Raspbian 13 "trixie").
- **[Pi-Star](https://www.pistar.uk/): not tested yet.** Pi-Star writes the same log
  files and uses the same config file, so it may work, but nobody has tried it.
  The installer has code for Pi-Star's read-only file system, and that code has not
  been tested either. If you try it, please open an issue and say what happened.
- A Raspberry Pi: 64-bit (`aarch64`) or 32-bit (`armv7l`, `armv6l`).
- SSH access to the hotspot, with `sudo`.
- Port **8080** free on the hotspot. WPSD does not use it, and the WPSD firewall
  already allows it. You can choose another port.

## Before you install

> [!CAUTION]
> **Take a backup of your hotspot first.** The best backup is a full image of the
> SD card, made on another computer, for example with `dd` or Win32 Disk Imager.
> At the very least, download your settings from WPSD's **Backup Configuration**
> page (`http://<your-hotspot>/admin/config_backup.php`). If something goes wrong,
> you can then put the card back exactly as it was.

> [!WARNING]
> **The one-line install pipes a script from the internet into `sudo bash`.** That
> runs code you have not read, as root, on your hotspot. Only do it if you trust
> this repository. If you are not sure, **read [`install.sh`](install.sh) first**, or
> use [Install without piping to bash](#install-without-piping-to-bash) below.

> [!IMPORTANT]
> **This is not part of WPSD or Pi-Star, and they do not support it.** Do not ask
> the WPSD or Pi-Star teams for help with it. If WPSD misbehaves after you install
> this, uninstall it (see [Uninstall](#uninstall)) before you report a problem to
> them. There is no warranty of any kind: see the [License](#license).

What the installer changes, so you know what to check or undo:

- It adds `/opt/mmdvm-live/` (one program file) and
  `/etc/systemd/system/mmdvm-live.service`, and starts that service.
- It does **not** change WPSD, its settings, its web server, its firewall, or any
  other file.
- The service only reads files. It runs as the `mmdvm` user, not as root.

## Install

1. Open an SSH session to your hotspot. For example:

   ```sh
   ssh pi-star@pi-star.local
   ```

   Use your hotspot's own address and user if they are different.

2. Run the installer:

   ```sh
   curl -fsSL https://raw.githubusercontent.com/imagesafari/wpsd-mmdvm-live/master/install.sh | sudo bash
   ```

   The installer does these steps:

   - It downloads the program for your Pi from the latest release.
   - It checks the program against the release's SHA-256 checksums.
   - It puts the program in `/opt/mmdvm-live/` and starts it as a service.

   When it is done, it shows the address to open:

   ```text
   mmdvm-live: mmdvm-live v0.2.0 is running
   mmdvm-live: open http://192.168.1.50:8080/
   ```

3. Open that address in a browser. The **WPSD admin** link at the top right goes to
   your normal WPSD dashboard.

### Install without piping to bash

This is the safer way. You read the script and check the program before anything
runs as root. Use it also if your hotspot cannot reach GitHub.

1. Download `install.sh` from this repository.
2. From the [latest release](https://github.com/imagesafari/wpsd-mmdvm-live/releases/latest),
   download the program that matches your Pi. Run `uname -m` on the hotspot to find
   which one:

   | `uname -m` | File |
   |---|---|
   | `aarch64` | `mmdvm-live-linux-arm64` |
   | `armv7l` | `mmdvm-live-linux-armv7` |
   | `armv6l` | `mmdvm-live-linux-armv6` |

3. Check the file against `SHA256SUMS` from the same release:

   ```sh
   sha256sum -c --ignore-missing SHA256SUMS
   ```

4. Copy both files to the hotspot, for example with `scp`, and run:

   ```sh
   sudo bash install.sh --binary ./mmdvm-live-linux-arm64
   ```

### Use a different port

```sh
curl -fsSL https://raw.githubusercontent.com/imagesafari/wpsd-mmdvm-live/master/install.sh | sudo bash -s -- --port 8081
```

If the WPSD firewall is on and you choose a port other than 8080, you must allow
that port yourself. Add a rule to `/root/ipv4.fw`, which WPSD's firewall reads.

## Update

Run the install command again. It replaces the program and restarts the service.
Your port choice is not remembered, so give `--port` again if you changed it.

## Uninstall

```sh
curl -fsSL https://raw.githubusercontent.com/imagesafari/wpsd-mmdvm-live/master/install.sh | sudo bash -s -- uninstall
```

This stops the service and removes `/opt/mmdvm-live/`,
`/etc/systemd/system/mmdvm-live.service`, and any override you made with
`systemctl edit`. Nothing else was changed.

## Troubleshooting

**The page says "no calls yet" and shows no links.** Read the service log:

```sh
journalctl -u mmdvm-live -n 30
```

If the log says `no MMDVM log yet at ...`, the program cannot find the MMDVMHost
log. It reads the `[Log]` section of `/etc/mmdvmhost` to find it: `FilePath`
(normally `/var/log/pi-star`), `FileRoot` (normally `MMDVM`) and `FileRotate`.

**The modem shows "modem ?".** The logs read at start-up do not show the modem
opening or closing. The program reads today's and yesterday's logs. If MMDVMHost
has been running for longer than that, the state is unknown until it restarts.

**The page does not load from another computer.** Check that the service runs
(`systemctl status mmdvm-live`) and that the page loads on the hotspot itself
(`curl -s http://127.0.0.1:8080/api/status | head -c 200`). If it loads there, a
firewall is blocking the port.

**Times look wrong.** The page shows times in your browser's time zone.

## What it does not do

- It changes nothing. It has no settings pages, no link or unlink buttons, and no
  login. Use WPSD for all of that.
- It does not show POCSAG, M17, NXDN links, or the ircDDBGateway log.

## How it works

| Shows | Read from |
|---|---|
| Calls, modem, D-Star link | MMDVMHost log, for example `/var/log/pi-star/MMDVM-2026-11-30.log` |
| DMR, XLX, YSF and P25 links | DMRGateway, YSFGateway and P25Gateway logs in the same folder |
| Station | `/etc/mmdvmhost` |
| Caller name, city, state, country | `/usr/local/etc/user.csv`, then `/usr/local/etc/DMRIds.dat` for the name |
| Country flags | `/usr/local/etc/countries.json` (callsign prefixes) and WPSD's flag images |
| Mode hang times, paused modes | `/etc/mmdvmhost` (re-read when it changes) and `/etc/<mode>_paused` |
| Talkgroup names | `/usr/local/etc/BM_TGs.json` |
| System | `/proc` and `/sys` |

- **Start-up:** the program reads today's and yesterday's logs to fill in the page.
- **While it runs:** it checks the logs twice a second for new lines. A new log
  file starts at midnight UTC, and the program moves to it.
- **Browser updates:** browsers connect to `/events` (Server-Sent Events) and
  receive the new state only when something changes.
- **JSON:** `GET /api/status` returns the same data, for scripts.

The service runs as the `mmdvm` user, with a 48 MB memory limit and a low CPU
priority.

### Command-line options

The installer starts the program with `-listen :8080`. To change other options,
run `sudo systemctl edit mmdvm-live` and add an override like this one. The empty
`ExecStart=` line is required, because it clears the original command:

```ini
[Service]
ExecStart=
ExecStart=/opt/mmdvm-live/mmdvm-live -listen :8080 -rows 100
```

An update with the installer rewrites the main unit file but keeps this override.

| Option | Default | Meaning |
|---|---|---|
| `-listen` | `:8080` | Address and port to serve on |
| `-mmdvmhost` | `/etc/mmdvmhost` | MMDVMHost config |
| `-logdir` | from `[Log] FilePath` | Log folder |
| `-dmrgateway`, `-ysfgateway`, `-p25gateway` | `/etc/...` | Gateway configs, for their `[Log]` settings |
| `-usercsv` | `/usr/local/etc/user.csv` | RadioID user file: caller name and location |
| `-dmrids` | `/usr/local/etc/DMRIds.dat` | ID file: caller name when the user file has none |
| `-countries` | `/usr/local/etc/countries.json` | Callsign prefixes, for flags |
| `-flagdir` | `/var/www/dashboard/images/flags/250px` | Flag images (WPSD ships them) |
| `-tgnames` | `/usr/local/etc/BM_TGs.json` | Talkgroup names |
| `-rows` | `50` | Rows in the last-heard list |
| `-wpsd-url` | `/` | Where the **WPSD admin** link goes |
| `-version` | | Print the version and exit |

## Build from source

You need Go 1.24 or later.

```sh
make test                       # go vet and every test
make dist VERSION=v0.2.0        # binaries for arm64, armv7 and armv6, plus SHA256SUMS, in dist/
scripts/dev-deploy.sh pi-star@pi-star.local   # build for that Pi and install it there
```

The tests include a comparison with WPSD itself:

- `internal/state/golden_test.go` checks that the last-heard rows match the rows
  WPSD's own PHP code makes from the same log (`testdata/wpsd-lastheard.json`).
- To make that file again, run `tools/wpsd-golden/run.sh` with Docker and a copy of
  a WPSD dashboard. WPSD's code is GPL and is not included here.
- The logs in `testdata/` come from a real hotspot. Callsigns, IDs, location and
  addresses in them are replaced with placeholders.

## Run the benchmark

The `bench/` folder holds the scripts that made the table above. You need SSH
access to the hotspot, and on your computer: `bash`, `python3`, `node` with the
`playwright` package (`npm install playwright`, then `npx playwright install chromium`).

```sh
bench/run.sh pi-star@pi-star.local          # 180 s per phase, 5 cold loads
bench/run.sh pi-star@pi-star.local 60 3     # quicker: 60 s per phase, 3 loads
```

It runs four phases in turn (no tab, one WPSD tab, no tab, one mmdvm-live tab), then
the cold loads and the on-Pi timings. It writes `bench/results/latest.json` and prints
the table. **Close every dashboard tab first**, on every device. An open tab
somewhere else changes the baseline. The run checks for open dashboards before
it starts, before the second baseline and after the last phase
(`bench/clients.sh`), and stops if it finds one. The report also warns you if the
two baselines differ.

Set `LIVE_URL` if mmdvm-live is not on port 8080, and `WPSD_URL` if WPSD is not on
port 80.

## Credits

mmdvm-live only shows what other people's software does. All the real work is
theirs:

- [WPSD](https://wpsd.radio/) by Chip Cuccio, W0CHP: the hotspot software this was
  built for.
- [Pi-Star](https://www.pistar.uk/) by Andy Taylor, MW0MWZ: the hotspot software WPSD
  grew from.
- [MMDVMHost](https://github.com/g4klx/MMDVMHost),
  [DMRGateway](https://github.com/g4klx/DMRGateway),
  [YSFClients](https://github.com/g4klx/YSFClients),
  [P25Clients](https://github.com/g4klx/P25Clients) and
  [ircDDBGateway](https://github.com/g4klx/ircDDBGateway) by Jonathan Naylor, G4KLX,
  and contributors: the programs that run the modem and the networks, and write the
  logs this page reads.
- [MMDVM_HS](https://github.com/juribeparada/MMDVM_HS) by Andy Uribe, CA6JAU, and
  contributors: the firmware on most hotspot boards.

Thank you.

This is a community project and is not affiliated with or endorsed by WPSD,
Pi-Star or the MMDVM projects.

## License

[GLWTPL](LICENSE) — the [Good Luck With That Public License](https://github.com/me-shaon/GLWTPL).
