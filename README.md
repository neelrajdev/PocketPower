# PocketPower

PocketPower lets an Android phone control a Windows laptop over the local
network or Tailscale. Version 1.1.0 adds:

- **Power**: Sleep, Restart, Shut down (with a 10 second Cancel window),
  Lock, Lock + Mute.
- **Media keys**: Play/Pause, Next, Volume up, Volume down, Mute.
- **Sleep timer**: "Sleep in 15 / 30 / 60 min", with Cancel.
- **Find my laptop**: a loud beep for about 4 seconds.
- **Laptop status**: battery percent and charging, CPU load, free disk space.
- **Ping me when done**: a tiny local HTTP endpoint so scripts can make the
  phone buzz. One `curl` line. See Part 4.
- **Custom buttons**: buttons you define on the laptop tray (max 20). They
  appear on the phone. Commands run hidden.
- **Clipboard and files**: send a clipboard text, use the Android share sheet
  to send text or a link, send a file from the phone to the laptop, and
  download files from the laptop's shared folder to the phone.
- **Activity log** in the tray: time, action and the phone that sent it (last
  50 actions).

There is no touchpad, no keyboard mode, no screen viewing and no notification
mirroring. That is on purpose. Both apps stay small:

- **Laptop agent**: one Go executable, about 6 MB on disk. No Electron, no
  browser engine, no console window. It lives in the system tray and keeps its
  heap at 6 MB or less.
- **Phone app**: native Kotlin with Jetpack Compose. No Flutter, no React
  Native, no networking library. The release APK is about 1 MB.

There is no cloud account and no relay server of our own. The phone talks to
the laptop directly.

```
agent/      Windows laptop daemon (Go, single .exe) + tests + smoke test script
android/    Android client (Kotlin, Jetpack Compose) + tests
.github/    GitHub Actions workflow that builds and attaches release files
```

## Download (no build needed)

Every release is on the [Releases page](../../releases/latest). A release
contains these files:

| File | What it is |
| --- | --- |
| `PocketPower.exe` | Windows laptop agent, 64-bit Intel/AMD (most laptops) |
| `PocketPower-arm64.exe` | Windows laptop agent, 64-bit ARM (Surface Pro X, Snapdragon laptops) |
| `PocketPower.apk` | Android phone app, Android 8.0 or newer. Signed with a debug key so it installs directly. |
| `PocketPower-unsigned.apk` | The same app, unsigned release build, for signing with your own key (for example `apksigner sign`). |

---

## Part 1: Install and set up the Windows laptop

### 1.1 Pick the right file

- Almost every Windows laptop (Intel or AMD chip): use `PocketPower.exe`.
- A Windows laptop with an ARM chip (Snapdragon, Surface Pro X): use
  `PocketPower-arm64.exe`.

To check the chip: **Settings → System → About → System type**.

### 1.2 Put the file in a folder you keep

Make a folder such as `C:\Users\<you>\PocketPower\` and move the exe there.
Do this **before** you turn on auto-start. The auto-start entry remembers the
exact path, so moving the exe later breaks auto-start (turn the toggle off and
on again after a move).

### 1.3 Start it

Double-click the exe. Nothing opens on the taskbar. Look at the system tray
(the small icons near the clock, bottom right). You see a green power icon. If
Windows hides new tray icons, click the small `^` arrow to find it.

If Windows SmartScreen shows a warning ("Windows protected your PC") start it
with **More info → Run anyway**, or right-click the file → **Properties** →
tick **Unblock** → **OK**.

### 1.4 Allow it in Windows Firewall

The first time, Windows Firewall asks for network access. Tick **Private
networks** and click **Allow access**. This is needed so the phone can reach
the laptop.

If you missed the prompt, or the phone cannot find the laptop, add the rule by
hand (PowerShell as Administrator):

```powershell
New-NetFirewallRule -DisplayName "PocketPower" -Direction Inbound -Program "C:\Users\<you>\PocketPower\PocketPower.exe" -Protocol TCP -LocalPort 47824 -Action Allow -Profile Private
New-NetFirewallRule -DisplayName "PocketPower discovery" -Direction Inbound -Program "C:\Users\<you>\PocketPower\PocketPower.exe" -Protocol UDP -LocalPort 47823 -Action Allow -Profile Private
```

The agent uses TCP 47824 for the API and UDP 47823 for discovery. It listens
on all interfaces, so this also covers the Tailscale network.

### 1.5 Turn on auto-start (optional)

Click the tray icon, then click **Start with Windows** so it gets a tick. This
adds one entry under the current user's Run key
(`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`). No admin rights are
needed and no Windows service is installed. Click it again to remove the tick.

### 1.6 Learn the tray menu

Click the green power icon in the tray:

- **Status: Running (click to pause)** — click it to pause. The icon turns
  amber and the item reads **Status: Paused (click to resume)**. While paused
  the laptop refuses pairing and all commands. Cancel still works, so a
  waiting shutdown can always be stopped.
- **Pairing code: 123456 (valid 5 min)** — the one-time code you type on the
  phone. Click the item for a fresh code at once.
- **Paired phones: N** — open it to see each phone. Click
  **Unpair <phone name>** to remove that phone. It stops working right away.
- **Custom commands: N** — add, edit, reload or remove custom phone buttons
  (see Part 4).
- **Files** — open the shared folder (files for the phone) or the folder of
  phone files (files the phone sent).
- **Copy ping key for scripts** — copies the local key for `POST /v1/ping`
  (see Part 4).
- **Activity log: N** — the last actions with time, action and phone name.
- **Start with Windows** — auto-start toggle (see 1.5).
- **Quit PocketPower** — stops the agent.

Data files are in `%APPDATA%\PocketPower\`:

| File | What it holds |
| --- | --- |
| `state.json` | paired phones, their keys and the ping (`script_key`) key. Delete it to unpair every phone at once. |
| `commands.json` | your custom buttons. Edit it in Notepad from the tray. |

By default both file folders are `C:\Users\<you>\Downloads\PocketPower\`.

---

## Part 2: Install and set up the Android phone

### 2.1 Install the APK

1. Download `PocketPower.apk` from the Releases page on the phone.
2. Open it (Downloads → tap the file). Android asks for permission to install
   unknown apps for the browser or file manager you use. Tap **Settings**,
   turn on **Allow from this source**, go back, then tap **Install**.
3. Tap **Open**.

Android 13 and newer ask for notification permission on first start. Allow it
if you want the "Ping me when done" notification. If you say no, the ping
still shows as a green banner inside the app.

The app keeps the paired key in its own private storage. Files you download
from the laptop go to `Downloads/PocketPower`.

### 2.2 Pair with the laptop

1. Put the phone on the **same Wi-Fi** as the laptop, or connect the laptop to
   the phone's **hotspot**.
2. Start PocketPower on the laptop and look at the tray code (click the tray
   icon → **Pairing code: 123456**).
3. Open the app. It shows **Pair with your laptop** and, after a few seconds,
   a green card: **Found on this network — <laptop name>**.
4. Type the 6-digit code in **6-digit pairing code** and tap **Pair**.
5. The home screen opens and shows **Connected** and **Same Wi-Fi** (or
   **Phone hotspot**).

If the laptop is not found on the local network, type its Tailscale name or IP
in the **Away from home?** field first (see Part 3). You can pair that way too.

What pairing does: the laptop checks the code, makes a random key for this
phone, saves it, and sends it to the phone once. The code is used up right
away. Five wrong codes lock pairing for 30 seconds.

### 2.3 Use the app

The home screen has these cards:

- **Cancel card** (only while a shutdown or restart waits): "Shutting down in
  8 s" and a big **Cancel** button. Tap it to stop the action.
- **Laptop power**:
  - **Sleep** — one tap. The laptop suspends to RAM (not hibernate).
  - **Restart** — asks to confirm. The laptop restarts after 10 seconds.
  - **Shut down** — asks to confirm. The laptop turns off after 10 seconds.
  - **Lock** — locks the Windows desktop (like Win+L).
  - **Lock + Mute** — locks the desktop and toggles the system mute.
  - **Find my laptop** — the laptop beeps loudly for about 4 seconds.
  - **Mute** — toggles the system mute.
- **Media keys**: **Play / Pause**, **Next**, **Vol −**, **Vol +**.
- **Sleep timer**: tap **15 min**, **30 min** or **60 min**. The card shows
  "Sleep in 28:41" and a **Cancel sleep timer** button. A new choice replaces
  the old timer.
- **Laptop status**: connected path, battery percent and charging state, CPU
  load and free disk space. The phone asks for these numbers only while the
  app is open (about every 4 seconds). When the app is closed, nothing is
  fetched.
- **Custom buttons**: one button for each command defined on the laptop tray.
- **Files**: **Send a file to the laptop** (picks any file; it goes to
  `Downloads\PocketPower` on the laptop), and **Files on the laptop** / **Refresh**
  with a **Download** button per file. Downloads are saved to
  `Downloads/PocketPower` on the phone.
- **Daily use**: laptop status line, and **Send clipboard text to laptop**
  (up to 8000 characters).
- **Share sheet**: in any app, share text or a link and pick **PocketPower**.
  The text goes to the laptop clipboard when the laptop is connected. Press
  Ctrl+V on the laptop.
- **Forget this laptop** clears the phone side. Unpair on the laptop as well
  if you want it gone from the tray list.

The buttons turn off while the laptop is offline, paused, or while a command
is on its way.

Plain errors you may see:

| Message | What to do |
| --- | --- |
| Laptop is offline. Check that PocketPower is running… | Start the agent on the laptop. Check both devices are on the same Wi-Fi or hotspot. |
| Not on the same network. Connect both devices… | The phone sees no laptop and has no Tailscale address saved. Join the same network, or set up Tailscale (Part 3). |
| Laptop is offline. Cannot reach it over Tailscale… | Turn Tailscale on for both devices. Check the phone has internet. |
| Laptop is paused. Resume it in the laptop tray app. | Click **Status: Paused** in the tray. |
| The pairing code is wrong or expired… | Click the pairing code in the tray for a new code. |
| The phone clock and the laptop clock do not match… | Set automatic date and time on both devices. |
| This phone is not paired with this laptop. Pair it again. | The phone was unpaired on the laptop, or the laptop state file was deleted. Pair again. |
| Too many phones are paired… | Unpair an old phone in the tray (the limit is 8). |
| That custom button no longer exists… | The button was removed in the tray. Open the card again after the next refresh. |
| The file is too large. The limit is 100 MB. | Use a smaller file. |
| The file transfer was interrupted. Try again. | Check the connection (Wi-Fi, hotspot or Tailscale) and send it again. |

---

## Part 3: Set up Tailscale for use away from home

Tailscale makes a private network between your own devices. It works through
mobile data and any Wi-Fi. PocketPower uses it as the third path: no relay
server of our own, no port forwarding, no router changes.

### 3.1 Laptop

1. Install Tailscale for Windows: <https://tailscale.com/download/windows>.
2. Run the installer and sign in (Google, Microsoft, GitHub or email). If you
   do not have an account, the sign-in page creates one for you.
3. After sign-in, the Tailscale tray icon shows **Connected**. The laptop gets
   an address in the `100.64.0.0/10` range and a name like
   `neel-laptop.tailxxxx.ts.net`.
4. Find the address: click the Tailscale tray icon, or run `tailscale ip -4`
   in PowerShell.
5. Restart PocketPower if it was already running before Tailscale.

If the phone cannot connect over Tailscale, add the firewall rule for the
profile **Any**:

```powershell
Set-NetFirewallRule -DisplayName "PocketPower" -Profile Any
Set-NetFirewallRule -DisplayName "PocketPower discovery" -Profile Any
```

### 3.2 Phone

1. Install Tailscale from the Play Store and open it.
2. Tap **Sign in** and use the **same account** as on the laptop.
3. Turn the switch on. The notification bar shows a key icon (VPN).

### 3.3 Away use

1. Phone on mobile data (or any other Wi-Fi). Tailscale on, on both devices.
2. Open PocketPower. If the phone was paired at home, the laptop's Tailscale
   address was saved from the laptop's discovery beacon. The app looks for a
   laptop on the local network for about 4 seconds, then tries Tailscale.
   When it connects, the path pill says **Tailscale**.
3. If the phone is **not paired yet** and is away from home:
   - In the tray on the laptop, click the pairing code for a fresh code.
   - In the app, type the laptop's Tailscale name (for example
     `neel-laptop.tailxxxx.ts.net`) or its `100.x.y.z` address in
     **Away from home? Tailscale name or IP**.
   - Type the 6-digit code and tap **Pair**.
4. The phone shows the laptop status **Online over Tailscale**. All buttons
   and file transfers work the same.

### 3.4 Check it without the phone

On the laptop, open `http://<laptop-tailscale-ip>:47824/v1/info` in a browser
on any device that is signed in to your tailnet. You get a small JSON answer
with the laptop name. If that fails, Tailscale or the firewall is the problem,
not PocketPower's pairing.

---

## Part 4: New features in 1.1.0

### 4.1 Cancel window for shut down and restart

When the phone sends **Shut down** or **Restart**, the laptop does not act at
once. It waits 10 seconds. The phone shows a card with the countdown
("Shutting down in 8 s") and a **Cancel** button. Tap **Cancel** and the laptop
stays on. If you do nothing, the action runs when the countdown reaches zero.

- A second shut down or restart request replaces the waiting one.
- Cancel works even when the laptop is paused.
- The tray does not show the countdown; it shows the action in the activity
  log ("shutdown requested (10 s to cancel)" and "shutdown (done)").

### 4.2 Lock, media keys, Find my laptop

- **Lock** uses the Windows `LockWorkStation` call, the same as Win+L.
- **Lock + Mute** locks the desktop, then sends the Windows mute key.
- **Mute**, **Vol −**, **Vol +**, **Play / Pause**, **Next** send the normal
  Windows media keys to the laptop. They behave like pressing the keys on the
  laptop keyboard.
- **Find my laptop** calls the Windows `Beep` function five times (about 4
  seconds). It does not use the app volume. On laptops whose beeper is
  emulated by the sound card, Windows may still lower it while the system is
  muted. If the laptop stays silent, check the system mute state first.

### 4.3 Sleep timer

Tap **15 min**, **30 min** or **60 min**. The laptop sleeps when the timer
ends. The phone shows the countdown. **Cancel sleep timer** stops it. If the
agent is closed or the laptop restarts before the end, the timer is gone
(timers live in memory only).

### 4.4 Laptop status

While the app is open and connected, each status poll (about every 4 seconds)
also returns:

- battery percent and charging state (from `GetSystemPowerStatus`; a desktop
  shows **No battery**),
- CPU load in percent (busy time since the last poll, from `GetSystemTimes`),
- free and total space on the system drive (`GetDiskFreeSpaceEx`).

Nothing is fetched while the app is closed. The agent does no background
sampling, so it stays light.

### 4.5 "Ping me when done" (scripts → phone)

On the laptop, a script can tell the phone "done" with one `curl` line.

1. In the tray, click **Copy ping key for scripts**. The key is copied to the
   clipboard and shown in a small dialog. It is also saved in
   `%APPDATA%\PocketPower\state.json` as `script_key`.
2. In your script, call:

```bash
curl -X POST http://127.0.0.1:47824/v1/ping -H "X-PP-Script-Key: PASTE-KEY-HERE" -d "Build finished"
```

That is all. The text can be plain (as above) or JSON:
`-H "Content-Type: application/json" -d "{\"text\":\"Build finished\"}"`.
The text is cut to 200 characters. Without the right key the laptop answers
401 and ignores the call.

The phone gets the ping in the next status poll (about every 4 seconds) and
shows a notification **Ping from <laptop>** with the text and a vibration. If
you denied notification permission, it shows as a green banner in the app.

**Limits of the ping:**

- The phone has no always-on background service. The ping arrives only while
  the PocketPower app is open and connected (in the foreground).
- The app cannot push to the phone when it is closed. When you open the app
  later, the last ping is shown once as a banner (or notification if the app
  is open). There is no cloud push service.
- The laptop keeps only the latest ping. Two pings before the phone polls
  show as one.
- The ping uses only the local script key, not a phone signature. Scripts on
  the laptop use it; paired phones never see the key. Treat the key like a
  password. Delete `script_key` from `state.json` (with PocketPower closed) to
  make a new one.

### 4.6 Custom buttons

1. In the tray, open **Custom commands** → **Add or edit commands… (opens
   Notepad)**. The file `%APPDATA%\PocketPower\commands.json` opens.
2. Add entries like this and save:

```json
{
  "commands": [
    { "name": "Build app", "command": "npm run build" },
    { "name": "Open notes", "command": "notepad.exe C:\\Users\\me\\notes.txt" },
    { "name": "Music", "command": "start spotify" }
  ]
}
```

3. Close Notepad. PocketPower reads the file again at once. The buttons show
   up on the phone after the next status poll (about 4 seconds).
4. To remove a button, use **Custom commands** → **Remove  <name>** in the
   tray, or delete the entry in the file and click **Reload commands file**.

Rules and limits:

- At most **20** buttons. Extra entries are ignored.
- **Name**: 1–40 characters, no control characters (no newlines).
- **Command**: 1–512 characters, one line, no control characters. It runs
  through `cmd.exe /c`, hidden (no window), in the background.
- Bad entries are skipped when the file is read. A broken file is renamed
  `commands.json.broken` and an empty one is created, so the tray never
  crashes.
- Each button has a random ID. The phone receives only the ID and the name,
  never the command line.
- The command runs as your Windows user, with your rights. A button runs the
  command once per tap. PocketPower does not wait for it or show its output.
- While the laptop is paused, custom buttons are refused like other commands.

### 4.7 Files both ways

The same folder on the laptop is used both ways by default:
`C:\Users\<you>\Downloads\PocketPower\`.

- **Phone → laptop**: in the app, tap **Send a file to the laptop** and pick a
  file. The file goes in 128 KB chunks to `Downloads\PocketPower` on the
  laptop. A file with the same name gets a new name like `notes (1).txt`. Only
  the base name is kept (`C:\Windows\evil.exe` becomes `evil.exe`); names
  Windows does not allow (`CON`, `NUL`, `COM1` and so on) are refused. Limit:
  100 MB per file.
- **Laptop → phone**: put files in the laptop's shared folder (tray →
  **Files** → **Open shared folder (files for phone)**). In the app, tap
  **Show files** / **Refresh**, then **Download**. The file is saved to
  `Downloads/PocketPower` on the phone (Android 10 and newer, through the
  system Downloads folder). On Android 8 and 9 it goes to the app's own
  Downloads folder, so no storage permission is needed. Files starting with
  `.` are hidden from the list.

How it works: every chunk is a normal signed phone request (`POST /v1/file`,
`GET /v1/file`, `GET /v1/files`) with the same HMAC signature as other
commands. Upload chunks carry `X-PP-File-Id`, `X-PP-File-Name` (base64),
`X-PP-File-Offset` and `X-PP-File-Final: 1` on the last chunk. Chunks must
arrive in order; a gap gives "file transfer interrupted". Download chunks are
256 KB each and carry `X-PP-File-Total`. Temp upload parts are named
`.pp-<id>.part` and are renamed on the last chunk. If a transfer is cut off,
the `.part` file stays in the folder until you delete it.

Files are not encrypted on the wire: like all traffic, they use HTTP on your
LAN or inside the Tailscale tunnel.

### 4.8 Share sheet

Share text or a link from any app (browser, notes, chat) and pick
**PocketPower**. The app opens and sends the text to the laptop clipboard when
the laptop is connected. If the laptop is offline, the text waits in memory
until the app connects (one shared text at a time; a new share replaces it).

### 4.9 Activity log

The tray keeps the last 50 actions in memory: time, action and which paired
phone sent it. Examples: `lock screen`, `clipboard from phone`,
`custom: Build app`, `file from phone: report.pdf`, `shutdown requested (10 s
to cancel)`, `shutdown (done)`, `ping: Build finished`. Open **Activity log**
in the tray to see the newest 12 lines. The log is cleared when PocketPower
quits.

---

## How the phone finds the laptop (all three paths, one daemon)

| Path | How it works |
| --- | --- |
| Same Wi-Fi | The laptop sends a small UDP beacon (port 47823) to its subnet broadcast address, the multicast group `239.255.47.82` and `255.255.255.255` every 3 seconds. The phone listens and also sends a probe every 1.5 seconds; the laptop answers directly. Then the phone talks to the HTTP API on TCP 47824. |
| Phone hotspot | Same discovery. The laptop is a client of the phone's hotspot, so its broadcast reaches the phone, and the phone probes the hotspot subnet. No setup. |
| Tailscale | The agent listens on all interfaces, which includes the Tailscale interface. The phone uses the laptop's Tailscale name or IP on port 47824. The beacon carries the laptop's Tailscale address, so the phone saves it during LAN pairing. |

The phone decides "Same Wi-Fi" versus "Phone hotspot" by checking whether its
active network is Wi-Fi or not.

## How the security works

- Pairing code: 6 digits, valid 5 minutes, used once, 5 wrong tries → 30 s
  lock.
- Each paired phone gets a random 256-bit key. The laptop keeps it in
  `%APPDATA%\PocketPower\state.json`; the phone keeps it in private app
  storage.
- Every request except `/v1/info`, `/v1/pair` and `/v1/ping` carries a
  signature:

```
signature = hex(HMAC-SHA256(key, canonical))
canonical = "pp1" + "\n" + device_id + "\n" + unix_seconds + "\n" +
            nonce + "\n" + METHOD + "\n" + path + "\n" + sha256_hex(body)
```

Headers: `X-PP-Device`, `X-PP-Timestamp`, `X-PP-Nonce`, `X-PP-Signature`.
The laptop refuses a request when the device is unknown, the signature is
wrong, the timestamp is more than 5 minutes from the laptop clock, or the
nonce was already used. That covers every action, clipboard text and file
chunk. Only the known actions are accepted; any other action name is refused.

- `/v1/ping` is for local scripts. It needs `X-PP-Script-Key` (the
  `script_key` from `state.json`), checked in constant time. It cannot run
  anything; it only stores a short text for the phone.

Traffic is plain HTTP on your LAN or inside the encrypted Tailscale tunnel.
The signature stops other devices from sending commands. The pairing code
itself is sent in clear text, so pair on a network you trust. File transfers
are encrypted only by Tailscale when you use the Tailscale path.

---

## Build from source

### Laptop agent (Go 1.23 or newer)

```bash
cd agent
go test ./...
go build -trimpath -ldflags "-s -w -H windowsgui" -o PocketPower.exe .
```

`-H windowsgui` builds a windowless app, so no console window opens. Building
on Linux or macOS for Windows works the same way with
`GOOS=windows GOARCH=amd64 CGO_ENABLED=0` in front. For an ARM laptop use
`GOARCH=arm64`.

The agent runs headless on Linux/macOS for development (`go run .`): it prints
the pairing code and serves the API; power actions only work on Windows.

### Android app (JDK 17, Android SDK platform 35, build-tools 35.0.0, Gradle 8.10.2)

Open the `android` folder in Android Studio and press Run, or from a terminal:

```bash
cd android
gradle testDebugUnitTest assembleRelease
# Signed APK (debug key): app/build/outputs/apk/release/app-release.apk (about 1 MB)
gradle -PppUnsigned=true assembleRelease
# Unsigned APK: app/build/outputs/apk/release/app-release-unsigned.apk
adb install -r app/build/outputs/apk/release/app-release.apk
```

The release build shrinks unused code with R8. With `-PppUnsigned=true` it is
not signed, so sign it with your own key before installing it.

The GitHub Actions workflow in `.github/workflows/build-and-release.yml` runs
both test suites, builds the two Windows exes and both APKs on every push to
`main`, and attaches the four files to a GitHub Release when a release is
published.

---

## Test it

### Automated tests

Go agent (any OS):

```bash
cd agent
go test ./...
```

Covers: command signing (test vector, wrong key, tampered body, wrong path,
stale timestamp, replay), pairing codes, beacon parsing, the full HTTP API
(pairing, every action, unknown actions refused, paused state, clipboard,
replay, unpaired device), the cancel window (wait, status, cancel, replace,
cancel while paused), the sleep timer (valid and bad minutes, shown in
status, cancel, fires), new controls (lock, lock + mute order, media keys,
find), custom commands (validation, add/edit/remove, limit of 20, hand-edited
file, unknown ID), the ping endpoint (key check, plain and JSON text, length
cut, status), file transfer (signed upload in chunks, order check, rename,
name cleaning, reserved names, download in chunks, missing file), the state
file on disk, and the activity log (keeps 50).

Android unit tests (no device needed):

```bash
cd android
gradle testDebugUnitTest
```

Covers: the same signature test vector as the Go test, beacon parsing,
Tailscale range checks, plain error messages, the real HTTP client against a
local test server (status, commands, clipboard, pairing, errors), the new
commands and cancel result, full status parsing (pending, sleep timer, stats,
commands, ping), file upload chunks with headers, file list and download, and
all new error messages.

There is also a script that acts like the phone against a running agent:

```bash
cd agent
python3 scripts/smoke_test.py --code 123456 --no-power --ping-key YOUR-PING-KEY
```

Run it on the laptop itself (default host `127.0.0.1`) with the current code
from the tray. `--no-power` skips real power actions and only sends the safe
ones; the script still tests the sleep timer, the cancel window (it sends
shutdown and cancels it at once) and the ping endpoint when you pass
`--ping-key` from the tray.

### Manual test

1. Start PocketPower on the laptop. Put the phone on the same Wi-Fi.
2. Open the app. Pair with the 6-digit code. The home screen shows
   **Connected** and **Same Wi-Fi**.
3. Check **Laptop status**: battery (or **No battery** on a desktop), CPU
   load, disk free.
4. Tap **Lock**, then **Lock + Mute**. Unlock with your PIN.
5. Tap **Play / Pause**, **Next**, **Vol −**, **Vol +**, **Mute** with music
   playing.
6. Tap **Find my laptop**. The laptop beeps for about 4 seconds.
7. Choose **15 min** in the sleep timer, then tap **Cancel sleep timer**.
8. Tap **Shut down**, confirm, then tap **Cancel** on the countdown card. The
   laptop must stay on. Do the same with **Restart** and let the countdown
   finish. The laptop reboots.
9. On the laptop, add a custom button in the tray (**Custom commands** →
   **Add or edit commands…**), save, close Notepad. The button appears on the
   phone within a few seconds. Tap it. It runs hidden.
10. Tap **Send a file to the laptop** on the phone and pick a file. Check
    `Downloads\PocketPower` on the laptop.
11. Put a file in the laptop's shared folder (tray → **Files**), tap **Show
    files** and **Download** on the phone. Check `Downloads/PocketPower` on the
    phone.
12. Copy the ping key in the tray, run `curl` from Part 4.5, and watch the
    phone: a notification or banner appears within about 4 seconds.
13. Share text from a browser on the phone and pick PocketPower. Press Ctrl+V
    on the laptop.
14. Open the tray **Activity log** and check the lines.
15. Turn on Tailscale on both devices, turn off Wi-Fi on the phone, open the
    app. After a few seconds the path says **Tailscale**. All buttons work.

---

## Limits

- Sleep, restart, shut down, lock, media keys, mute, beep and custom commands
  only. There is no wake-from-sleep feature, no touchpad, no keyboard mode, no
  screen viewing and no notification mirroring.
- Not a Windows service. The agent starts when the user signs in (auto-start
  toggle) or when you run the exe.
- Discovery runs only while the app is in the foreground. There is no
  background service, which keeps RAM use low. The ping notification works
  only while the app is open.
- The cancel window is 10 seconds and lives in memory. If the laptop is shut
  down by another program or loses power, it does not help.
- The sleep timer lives in memory. Quitting the agent or restarting the laptop
  loses it.
- CPU load is the average since the last phone poll (about 4 seconds), not an
  instant sample. Battery and disk come from plain Win32 calls at poll time.
- **Find my laptop** uses the Windows `Beep` call. On some laptops the beep
  goes through the sound card and may be quiet while the system is muted.
- Custom buttons: at most 20, 40 characters for the name, 512 for the command,
  one line, run hidden through `cmd.exe /c`. No scheduled buttons, no output
  back to the phone.
- Files: 100 MB per file, 128 KB upload chunks, 256 KB download chunks, one
  file at a time. A cut-off upload leaves a `.pp-*.part` file in the folder.
  There is no delete or resume.
- Ping: only the latest message is kept, cut to 200 characters. The phone
  polls every 4 seconds while open. No delivery when the app is closed.
- Activity log: last 50 actions, in memory only; cleared on quit.
- Version 1.1.0 was checked in the repository setup: Go vet and tests,
  Windows amd64/arm64 cross-builds, Android unit tests, debug-signed and
  unsigned release builds, and a smoke test against the headless Linux build
  of the agent. **Not verified on real hardware**: the tray menus and icons on
  Windows, real lock/mute/media-key/beep/sleep/restart/shut down and clipboard
  calls, battery/CPU/disk readings on real hardware, Windows Firewall
  prompts, the Notepad edit flow, and the app on a real phone (layout,
  notifications, share sheet, file picker, Downloads saving, discovery,
  multicast, hotspot, Tailscale, RAM use).
