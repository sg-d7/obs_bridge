# OBS Bridge

[Magyar változat](README.md) · English version

OBS Bridge is a Windows program that lets you control an **OBS instance running on another computer** on the local network from a web browser. Up to 1–3 people can use it at the same time from a phone, tablet or laptop, with a shared password.

> **Note:** the web interface, log messages and error messages are in **Hungarian**. This guide quotes them in their original form, with an English translation in parentheses.

What you can do with it:
- switch scenes (in Studio Mode it sets the preview, and there is a transition button);
- start and stop streaming and recording, with a confirmation before stopping;
- pause the recording;
- see the stream and recording duration, and the name of the file being recorded;
- mute audio sources and set their volume in dB;
- toggle the visibility of the items in the edited scene, including items inside groups.

```
Browser ──HTTPS──> OBS Bridge (this program) ──obs-websocket──> OBS (other computer)
```

---

## System architecture

The system has three parties:
- **OBS**, on one computer;
- **the bridge** (`obs_bridge.exe`), on a Windows computer;
- **the clients**: the users' browsers on phones, tablets or laptops.

Clients **never connect to OBS directly**: they always control it through the bridge.

### Network overview

```mermaid
flowchart LR
    subgraph CL["Clients – any device on the local network"]
        direction TB
        C1["Phone<br/>(browser)"]
        C2["Tablet<br/>(browser)"]
        C3["Laptop<br/>(browser)"]
    end

    subgraph BC["Bridge computer – Windows"]
        direction TB
        B["obs_bridge.exe<br/>HTTPS server, port 8443"]
        D[("Data folder next to the exe<br/>config.json, sessions.json,<br/>cert.pem, obs_bridge.log")]
        B --- D
    end

    subgraph OC["OBS computer"]
        O["OBS Studio 30+<br/>built-in obs-websocket<br/>port 4455"]
    end

    C1 -- "HTTPS (encrypted)<br/>password login" --> B
    C2 -- "HTTPS" --> B
    C3 -- "HTTPS" --> B
    B -- "WebSocket (obs-websocket v5)<br/>with the OBS password" --> O
```

| Connection | Initiated by | Protocol and port | Protection | Firewall |
|---|---|---|---|---|
| Client → bridge | the browser | HTTPS, **8443** by default | TLS encryption; interface password, then a session cookie | an inbound rule is needed on the bridge computer (`install` adds it) |
| Bridge → OBS | the bridge | WebSocket, **4455** by default | OBS WebSocket password (challenge–response, the password itself never crosses the network); the traffic is **not encrypted**, so use it only on a trusted local network | an inbound rule for port 4455 is needed on the OBS computer |

- **Only the bridge needs to reach OBS.** Clients only need to know the bridge's address; the OBS address and password are stored in the bridge's configuration.
- **The bridge and OBS can run on the same computer.** In that case the OBS address is `127.0.0.1:4455`, and the OBS port does not need to be opened to the network.
- **1–3 clients** can use the interface at the same time, with a shared password. Every client sees the same state.

### How the bridge connects to OBS

```mermaid
sequenceDiagram
    participant B as Bridge
    participant O as OBS (obs-websocket)
    B->>O: connect (address from the Settings page)
    O-->>B: authentication challenge
    B->>O: response computed from the OBS password
    alt wrong password
        O-->>B: rejected
        Note over B: error on the interface: wrong OBS password
    else correct password
        O-->>B: accepted
        B->>O: query the version (OBS 30 or newer is required)
        B->>O: query scenes, Studio Mode, audio sources, items, stream and recording
        O-->>B: current state
        Note over B: connected from now on
        loop while the connection is alive
            O-)B: events, e.g. scene switch, mute, recording started
        end
    end
```

1. The bridge connects at startup and whenever the OBS settings are saved.
2. It authenticates with the OBS password and checks the OBS version.
3. It fetches the complete state. Only after that does the interface show it as connected.
4. From then on, OBS **notifies** the bridge of every change. The bridge keeps this in its own cached state and serves the clients from there.
5. If OBS cannot be reached or the connection drops, the bridge **keeps retrying**, with pauses growing from 2 seconds up to 30 seconds. After a dropped connection the first retry is immediate. Meanwhile the interface shows the reason in a red bar.

### How clients connect to the bridge

```mermaid
sequenceDiagram
    actor U as User
    participant K as Browser
    participant B as Bridge
    participant O as OBS
    U->>K: opens the bridge address (https, port 8443)
    K->>B: request page
    B-->>K: not logged in, so the login page
    U->>K: enters the password
    K->>B: login
    B-->>K: session cookie (valid for 30 days)
    K->>B: control page
    K->>B: open the live update channel (stays open)
    B-->>K: complete state
    U->>K: presses a scene button
    K->>B: command: switch scene
    B->>O: scene switch request
    O-->>B: OK
    B-->>K: response with the new state
    O-)B: event: the live scene changed
    B--)K: new state to every open browser
```

1. **Login.** The browser reaches the bridge over HTTPS. The first time, the self-signed certificate has to be accepted. After login the browser receives a session cookie, so there is no need to log in again for 30 days.
2. **Live updates.** The control page opens a channel that stays open (Server-Sent Events). On it the bridge first sends the complete state, then sends it **again on every change**, whether it was made from the interface or directly in OBS.
3. **Commands.** Pressing a button sends a short HTTPS request to the bridge, which forwards it to OBS. Through the OBS event the change appears in **every open browser**, not only in the one where the button was pressed.
4. **Disconnection.** If the browser's connection drops (e.g. a phone goes to sleep), it reconnects by itself and first receives the complete current state. So nothing is lost.

---

## 1. Preparation

### On the OBS computer

1. You need OBS Studio **30 or newer**; it already includes obs-websocket 5.3+.
2. In OBS, open **Tools → WebSocket Server Settings**:
   - turn on **Enable WebSocket server**;
   - the port can stay **4455**;
   - turn on **Enable Authentication**, and note the password (you can see it with **Show Connect Info**).
3. The Windows firewall must let port 4455 in from the local network. OBS usually asks about this on first start.
4. Note the IP address of the OBS computer (e.g. `ipconfig` → IPv4 Address).

### On the bridge computer

- Windows 10 or 11.
- A **writable folder** for the program, e.g. `C:\obs_bridge`. All data is stored next to the exe. Do not put it under `C:\Program Files`, because the program cannot write there by default.

The bridge can also run on the OBS computer itself. In that case the OBS address is `127.0.0.1:4455`.

---

## 2. Run modes

The program is a single `obs_bridge.exe` file. It can be run in two ways.

### a) Manual (console) mode – for trying it out

Open a command prompt in the folder and start it:

```
cd C:\obs_bridge
obs_bridge.exe
```

- The log goes to the console and to the `obs_bridge.log` file.
- To stop it, press **Ctrl+C**.
- It only runs while the command prompt window is open.

### b) As a Windows service – for permanent use

As a service, the bridge starts automatically when Windows starts, even without anyone logging in. If it stops, Windows restarts it.

Run the commands from a command prompt opened **as administrator**: Start menu → "cmd" → right-click → *Run as administrator*.

```
cd C:\obs_bridge
obs_bridge.exe install     install as a service
obs_bridge.exe start       start
obs_bridge.exe stop        stop
obs_bridge.exe uninstall   remove
```

`install` does the following:
- it registers a service named `obs_bridge`. The service runs under the restricted **LocalService** account, with delayed automatic start;
- it configures Windows to restart the service after 5, then 10, then 30 seconds if it stops;
- it gives the service write access to the program folder;
- it adds a firewall rule for the web interface port (8443 by default) for the **Private** and **Domain** network profiles.

> If the computer's network uses the "Public" profile, the firewall rule does not apply to it. In that case, set the network to **Private** in the Windows network settings.

You can run `install` again, for example after moving the exe or changing the port.

`uninstall` removes the service and the firewall rule. It does not touch the data in the folder (configuration, certificate, log).

As a service there is no console: everything goes to the log file.

> **Do not run** the manual and the service instance from the same folder at the same time. The second instance stops with an error message, because the folder is protected by a lock file.

### Exit codes

| Code | Meaning |
|---|---|
| 0 | success |
| 1 | error (e.g. no administrator rights, folder not writable, an instance is already running, invalid configuration) |
| 2 | unknown command; the program prints the usage help |

---

## 3. First start

1. Start the program manually or as a service (`install`, then `start`).
2. **Find the password for the web interface.** On first start the program generates a random password and prints it:
   - to the console when running manually;
   - in both modes to the `obs_bridge.log` file, in a line like this ("FIRST START – the interface password, write it down"):
     ```
     level=WARN msg="ELSŐ INDÍTÁS – a felület jelszava, jegyezd fel" jelszó=...
     ```
3. Open the web interface in a browser:
   - on the same computer: `https://localhost:8443`;
   - from another device: `https://<IP address of the bridge computer>:8443`.
4. **The browser warns that the certificate is not trusted.** This is expected, because the program uses its own self-signed certificate. You have to accept it once per device (e.g. in Chrome: *Advanced → Proceed*). You can also provide your own certificate, see section 4.
5. Log in with the password.
6. The program takes you to the **Beállítások** (Settings) page, because OBS is not configured yet. Enter:
   - **OBS címe** (OBS address): `IP:port`, e.g. `192.168.1.10:4455`;
   - **OBS WebSocket jelszó** (OBS WebSocket password): the password shown in OBS.
7. After saving, the bridge connects immediately. The green "OBS kapcsolódva" (OBS connected) label in the header shows that it worked.
8. Recommended: on the Settings page, **replace the generated password** with one you can remember.

<p align="center"><img src="docs/images/belepes.png" width="260" alt="The login page on a phone"></p>

*The login page on a phone: a single "Jelszó" (Password) field and the "Belépés" (Log in) button. With a wrong password an error message appears below the field.*

---

## 4. Using the web interface

### Control page (`/`)

> The screenshots were made with sample data: streaming and recording are running, and the "Kamera" (Camera) scene is live. The interface is in Hungarian; the English meaning is given in parentheses. The images can be regenerated with `go test -tags screenshots ./tools/screenshots`.

<p align="center"><img src="docs/images/vezerlo-telefon.png" width="320" alt="The control page on a phone"></p>

The control page on a phone, from top to bottom:

1. **Header:**
   - the green "OBS kapcsolódva" (OBS connected) label shows that the connection is alive; next to it are the *Beállítások* (Settings) and *Kijelentkezés* (Log out) buttons;
   - below it the name of the live scene ("Élő: Kamera" – Live: Camera). On a wider screen this moves into the first row too.
2. **Stream card:**
   - the red border and the "ÉLŐ" (LIVE) label show that the stream is running;
   - below it the elapsed time (01:23:45);
   - the "Stream leállítása" (Stop stream) button asks for confirmation first.
3. **Recording card:**
   - the "FELVÉTEL" (RECORDING) label, the elapsed time and the name of the recorded file (without the folder);
   - the "Szünet" (Pause) button pauses the recording. While paused, the button becomes "Folytatás" (Resume) and the time does not advance.
4. **Jelenetek (Scenes):**
   - the button with the red border is the live scene; pressing another button sends that scene live immediately;
   - the "Segéd: feliratok" (Helper: captions) scene is not shown because it is hidden on the Settings page.
5. **Elemek · Kamera (Items · Camera):**
   - the sources of the edited scene; a green switch means the item is visible;
   - "Alsó harmad" (Lower third) is a group (in bold), with its items indented below it. "Előadás címe" (Talk title) is currently hidden.
6. **Audio:**
   - "Mikrofon" (Microphone) is at −6 dB;
   - "Asztali hang" (Desktop audio) is muted: the button is a red "Némítva" (Muted), and the name and value are struck through;
   - the slider sets the volume between −60 and 0 dB.

<p align="center"><img src="docs/images/vezerlo-asztali.png" width="720" alt="The control page on a desktop computer"></p>

*On a desktop computer the same page uses a wider layout: the two outputs side by side, the scenes in one row.*

The parts of the interface in short:

- **Header:** the connection status and the name of the live scene. The *Beállítások* (Settings) and *Kijelentkezés* (Log out) buttons are here.
- **Red bar:** there is no connection to OBS; the reason is shown in it. The controls are disabled meanwhile. The bridge keeps retrying on its own, with pauses growing from 2 seconds up to 30 seconds.
- **Stream / Felvétel (Recording):**
  - start with one click; stopping asks for confirmation;
  - the elapsed time is shown while running;
  - for recording there is a **Szünet / Folytatás** (Pause / Resume) button, and the name of the recorded file is shown.
- **Jelenetek (Scenes):**
  - the scene with the red border is the live one;
  - in **Studio Mode** (if enabled in OBS) the scene buttons set the *preview* (green border), and the **Átmenet → élő** (Transition → live) button sends it live.
- **Elemek (Items):**
  - the sources of the *edited* scene, with switches. In Studio Mode this is the preview scene, otherwise the live scene;
  - items inside groups are shown indented;
  - nested scenes are not expanded.
- **Audio:**
  - every source that has audio, including global ones (desktop audio, microphone);
  - **Némítás** (Mute) button;
  - volume slider from −60 to 0 dB. The lowest position is "−∞", i.e. complete silence.

Every change, including changes made in OBS itself, appears **immediately** on every open interface.

#### In Studio Mode

<p align="center"><img src="docs/images/studio-mod.png" width="320" alt="The control page in Studio Mode"></p>

When Studio Mode is enabled in OBS:
- a green **"Stúdió mód"** (Studio Mode) label appears next to "Jelenetek" (Scenes);
- **a scene button does not send the scene live, it sets the preview.** In the picture "Prezentáció" (Presentation) is the preview (green border), while "Kamera" (Camera) is still live (red border);
- the **"Átmenet → élő"** (Transition → live) button sends the preview live, using the transition configured in OBS;
- the "Elemek" (Items) list shows the preview scene ("Elemek · Prezentáció"), so you can set what is visible on it before it goes live.

#### When there is no connection to OBS

<p align="center"><img src="docs/images/nincs-kapcsolat.png" width="320" alt="The control page without an OBS connection"></p>

When OBS cannot be reached (e.g. it is not running, or the address is wrong):
- **the header shows a red "Nincs OBS kapcsolat"** (No OBS connection) label, and below it a red bar gives the reason, here "Nem sikerült csatlakozni az OBS-hez" (Could not connect to OBS);
- **the buttons are disabled,** and the scene, item and audio lists are empty;
- **the bridge keeps retrying in the background.** As soon as OBS is reachable, the bar disappears and the lists return, without reloading the page.

### Settings page (`/beallitasok`)

| Section | Purpose |
|---|---|
| **OBS kapcsolat** (OBS connection) | The OBS address and password. Saving reconnects immediately. If you leave the password field empty, the saved password is kept. |
| **Elrejtés a vezérlő oldalon** (Hide on the control page) | Hide scenes (e.g. helper scenes) and audio sources. They stay hidden even after being renamed. The name of the live scene is shown in the header even if it is hidden. |
| **Felületi jelszó** (Interface password) | Change the password. The current password is required, and the new one must be at least 8 characters. After the change, **every other device is logged out**. |
| **Port és tanúsítvány** (Port and certificate) | The HTTPS port of the interface and your own certificate (paths of the PEM files). Takes effect **only after the bridge restarts**; until then a yellow bar indicates it. |

<p align="center"><img src="docs/images/beallitasok.png" width="320" alt="The Settings page"></p>

What the picture shows:
- **Yellow bar at the top:** the port has been changed (9443), but this only takes effect after the bridge restarts. Until then it is shown on every page.
- **OBS kapcsolat (OBS connection):** the saved OBS address. The password field is always shown empty; the program never sends the saved password back to the browser.
- **Elrejtés a vezérlő oldalon (Hide on the control page):**
  - every scene and audio source of OBS is listed;
  - "Segéd: feliratok" is checked, so it does not appear on the control page;
  - the list is only complete while the bridge is connected to OBS.
- **Felületi jelszó (Interface password):** the current password, then the new one twice.
- **Port és tanúsítvány (Port and certificate):** the yellow warning reminds you to run `obs_bridge.exe install` again after changing the port, otherwise the firewall does not let the new port in.

Each section is saved with its own "Mentés" (Save) button; the other sections are not changed by it.

**Changing the port:**
1. Save the new port.
2. As administrator, run `obs_bridge.exe install` again. This updates the firewall rule.
3. Restart: `obs_bridge.exe stop`, then `obs_bridge.exe start` (in manual mode, Ctrl+C and start again).

**Your own certificate** (e.g. made with `mkcert`):
- Enter the paths of the certificate file and the key file. A relative path is relative to the program folder.
- The bridge only saves a certificate that it can load.
- If at startup the given file can no longer be loaded, the program stops with an error. In that case, fix the file or remove the paths from `config.json`.
- If both fields are empty, the self-signed certificate is used.

### Session

A login is valid for 30 days and is extended while in use. It survives a restart of the program. *Kijelentkezés* (Log out) only logs out the current device.

---

## 5. Files in the program folder

| File | Contents |
|---|---|
| `obs_bridge.exe` | the program itself; the web interface is built into it |
| `config.json` | settings: port, certificate, OBS address, hidden items, passwords (encrypted or hashed) |
| `sessions.json` | sessions of logged-in devices (hashes only) |
| `cert.pem`, `key.pem` | the self-signed certificate (created on first start) |
| `obs_bridge.log` (+ `.1`–`.3`) | log; rotated at about 5 MB, 3 old copies are kept |
| `obs_bridge.lock` | lock file; prevents two instances from running |

- **The OBS password is encrypted and bound to the computer** (Windows DPAPI). If you copy the folder to another computer, you have to enter the password again on the Settings page; the interface warns you about this.
- **For backup** it is enough to save `config.json`.

---

## 6. Troubleshooting

| Symptom | What to do |
|---|---|
| "az adatmappa nem írható" (the data folder is not writable) | Move the program to a writable folder, e.g. `C:\obs_bridge`. |
| "ebből a mappából már fut egy obs_bridge példány" (an obs_bridge instance is already running from this folder) | An instance is already running (possibly as a service). Stop it, or use that one. |
| "hibás konfigfájl" (invalid configuration file) | `config.json` contains invalid JSON. Fix it, or rename it; the program then creates a new one at startup (and you have to enter the settings again). |
| "a saját tanúsítvány nem tölthető be" (the custom certificate cannot be loaded) | Fix the files, or remove the paths from the `tls` section of `config.json`. |
| The interface cannot be reached from another device | Check the firewall rule (`install` as administrator) and that the network uses the **Private** profile. The address must start with `https://` and use the right port. |
| "Nem sikerült csatlakozni az OBS-hez" (could not connect to OBS) | Is OBS running? Is the WebSocket server enabled? Are the IP and port correct? Does the OBS computer's firewall allow port 4455? |
| "Hibás OBS jelszó." (wrong OBS password) | Enter the OBS WebSocket password again on the Settings page. |
| "Nem támogatott OBS verzió" (unsupported OBS version) | Update OBS to version 30 or newer. |
| The OBS password has to be entered again | The configuration was copied from another computer (DPAPI). Enter the password again. |
| The service starts, then stops | Look at the end of `obs_bridge.log`: the startup error is written there. |
| Forgotten interface password | See below. |

### Forgotten interface password

1. Stop the bridge (`obs_bridge.exe stop` or Ctrl+C).
2. In `config.json`, set the value of `"passwordBcrypt"` to empty: `"passwordBcrypt": ""`.
3. If you want to log out every device, delete `sessions.json` as well.
4. Start it again. The program generates a new password and prints it to the console and the log, as on first start.

---

## 7. For developers

```
go build -o obs_bridge.exe .
go vet ./...
go test ./...
```

- The tests run without a real OBS, using a fake obs-websocket server.
- The requirements are in `spec.md`, the design decisions in `docs/dontesek.md` and the development notes in `CLAUDE.md`. These three are only in Hungarian.
- A detailed description of the source code: [`docs/source-code.md`](docs/source-code.md) (Hungarian: [`docs/forraskod.md`](docs/forraskod.md)).
