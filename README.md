# PocketPower

PocketPower lets an Android phone control a Windows laptop over the local
network or Tailscale. It does three things: **Sleep**, **Restart**, **Shut down**.
It also copies one clipboard text from the phone to the laptop.

Both apps are built to stay small in RAM and small on disk:

- **Laptop agent**: one Go executable, about 5.9 MB on disk. No Electron, no
  browser engine, no console window. It lives in the system tray and keeps its
  heap at 6 MB or less.
- **Phone app**: native Kotlin with Jetpack Compose. No Flutter, no React
  Native, no networking library. One power screen and a small pairing screen.
  The release APK is about 1 MB.

There is no cloud account and no relay server of our own. The phone talks to
the laptop directly.

```
agent/      Windows laptop daemon (Go, single .exe) + tests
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

---

## Part 1: Install and set up the Windows laptop

### 1.1 Pick the right file

- Almost every Windows laptop (Intel or AMD chip): use `PocketPower.exe`.
- A Windows laptop with an ARM chip (Snapdragon, Surface Pro X): use
  `PocketPower-arm64.exe`.

To check the chip: **Settings → System → About → System type**. It says
"64-bit operating system, x64-based processor" or "ARM-based processor".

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
  the laptop refuses pairing and all commands (the phone still sees "Paused").
- **Pairing code: 123456 (valid 5 min)** — the one-time code you type on the
  phone. It changes every 5 minutes. Click the item for a fresh code at once.
- **Paired phones: N** — open it to see each phone. Click
  **Unpair <phone name>** to remove that phone. It stops working right away.
- **Start with Windows** — auto-start toggle (see 1.5).
- **Quit PocketPower** — stops the agent. Only one copy can run at a time, so
  starting the exe twice does nothing extra.

The paired phones and their keys are saved in
`%APPDATA%\PocketPower\state.json`. Delete that file to unpair every phone at
once.

---

## Part 2: Install and set up the Android phone

### 2.1 Install the APK

1. Download `PocketPower.apk` from the Releases page on the phone.
2. Open it (Downloads → tap the file). Android asks for permission to install
   unknown apps for the browser or file manager you use. Tap **Settings**,
   turn on **Allow from this source**, go back, then tap **Install**.
3. Tap **Open**.

The app needs no runtime permissions. It uses the internet and Wi-Fi
multicast permissions that Android grants at install time. It keeps the paired
key in its own private storage.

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

- **Sleep** — one tap. The laptop suspends to RAM (not hibernate).
- **Restart** — asks to confirm, then reboots the laptop.
- **Shut down** — asks to confirm, then turns the laptop off.
- The **Connection** row always shows the path in use: **Same Wi-Fi**,
  **Phone hotspot** or **Tailscale**.
- **Daily use → Laptop status** shows online, paused, searching or offline.
- **Daily use → Send clipboard text to laptop**: type or paste text, tap
  **Copy to laptop clipboard**, then press Ctrl+V on the laptop (up to 8000
  characters).
- **Forget this laptop** (bottom) clears the phone side. Unpair on the laptop
  as well if you want it gone from the tray list.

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
4. Find the address: click the Tailscale tray icon. The menu shows the laptop
   name and its `100.x.y.z` address. Or open PowerShell and run
   `tailscale ip -4` (the Tailscale folder is in your PATH after install).
5. Restart PocketPower if it was already running before Tailscale. (The agent
   reads the Tailscale address fresh on each call, but restarting makes sure
   the tray state is clean.)

Allow PocketPower through Windows Firewall on the Tailscale network: the rule
from 1.4 already allows the exe on Private networks. When Tailscale asks
about its own network, allow it. If the phone still cannot connect over
Tailscale, add the same rule for the profile **Any**:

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
   work the same.

### 3.4 Check it without the phone

On the laptop, open `http://<laptop-tailscale-ip>:47824/v1/info` in a browser
on any device that is signed in to your tailnet. You get a small JSON answer
with the laptop name. If that fails, Tailscale or the firewall is the problem,
not PocketPower's pairing.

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
- Every request except `/v1/info` and `/v1/pair` carries a signature:

```
signature = hex(HMAC-SHA256(key, canonical))
canonical = "pp1" + "\n" + device_id + "\n" + unix_seconds + "\n" +
            nonce + "\n" + METHOD + "\n" + path + "\n" + sha256_hex(body)
```

Headers: `X-PP-Device`, `X-PP-Timestamp`, `X-PP-Nonce`, `X-PP-Signature`.
The laptop refuses a request when the device is unknown, the signature is
wrong, the timestamp is more than 5 minutes from the laptop clock, or the
nonce was already used. Only `sleep`, `shutdown` and `restart` are accepted.

Traffic is plain HTTP on your LAN or inside the encrypted Tailscale tunnel.
The signature stops other devices from sending commands. The pairing code
itself is sent in clear text, so pair on a network you trust.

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
the pairing code and serves the API, but power actions only work on Windows.

To start it again after a reboot, either use the tray toggle or make a
shortcut to the exe in `shell:startup`.

### Android app (JDK 17, Android SDK platform 35, build-tools 35.0.0, Gradle 8.10.2)

Open the `android` folder in Android Studio and press Run, or from a terminal:

```bash
cd android
gradle testDebugUnitTest assembleRelease
# APK: app/build/outputs/apk/release/app-release.apk (about 1 MB, debug-key signed)
adb install -r app/build/outputs/apk/release/app-release.apk
```

`gradle assembleDebug` makes a larger debug APK (about 8.8 MB). The release
build shrinks unused code with R8 and is signed with the local debug key, so it
installs directly. Use your own key if you publish it on a store.

The GitHub Actions workflow in `.github/workflows/build-and-release.yml` runs
both test suites, builds the two Windows exes and the APK on every push to
`main`, and attaches the three files to a GitHub Release when a release is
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
stale timestamp, replay), pairing codes (one-time use, expiry, rate limit),
beacon parsing and rejection of bad beacons, a live probe/reply over loopback
UDP, the full HTTP API with `httptest` (pairing, each action, unknown actions
like `hibernate`/`wake` refused, paused state, clipboard, replay, unpaired
device) and the state file on disk.

Android unit tests (no device needed):

```bash
cd android
gradle testDebugUnitTest
```

Covers: the same signature test vector as the Go test (both apps must make the
same HMAC), beacon parsing, Tailscale range checks, plain error messages, and
the real HTTP client against a local test server that checks signatures the
way the agent does.

There is also a script that acts like the phone against a running agent:

```bash
cd agent
python3 scripts/smoke_test.py --code 123456 --no-power
```

Run it on the laptop itself (default host `127.0.0.1`) with the current code
from the tray. `--no-power` skips the real sleep command.

### Manual test

1. Start PocketPower on the laptop. Put the phone on the same Wi-Fi.
2. Open the app. The pairing screen shows "Found on this network" with the
   laptop name. Type the 6-digit code and tap **Pair**.
3. The home screen shows **Connected** and **Same Wi-Fi**.
4. Tap **Sleep**: the laptop suspends. Wake it, then tap **Restart** and
   confirm: the laptop reboots. Open the app again, tap **Shut down** and
   confirm: the laptop turns off.
5. Turn the laptop on and open PocketPower if it is not auto-starting. Type
   text in the clipboard box, tap **Copy to laptop clipboard**, press Ctrl+V on
   the laptop.
6. Click **Status: Running** in the tray to pause. The phone shows **Paused**
   and the buttons turn off. Click again to resume.
7. Click **Unpair <phone>** in the tray. The phone shows "This phone is not
   paired with this laptop" and stops working.
8. Start the phone's hotspot, connect the laptop to it, open the app. The path
   says **Phone hotspot**.
9. Turn on Tailscale on both devices, turn off Wi-Fi on the phone (use mobile
data), open the app. After a few seconds the path says **Tailscale**.

---

## Limits

- Sleep, restart and shut down only. There is no wake-from-sleep feature.
- Not a Windows service. The agent starts when the user signs in (auto-start
  toggle) or when you run the exe.
- Discovery runs only while the app is in the foreground. There is no
  background service, which keeps RAM use low.
- Windows and Android builds were checked in this repository's setup: Go
  tests, Windows cross-builds, Android debug and release builds, Android unit
  tests, and a smoke test against the headless Linux build of the agent.
  Not checked on real hardware: the tray menu and icons on Windows, the real
  sleep/restart/shut down and clipboard calls, Windows Firewall prompts, and
  the app on a real phone (discovery, multicast, hotspot, Tailscale, layout,
  RAM use).
