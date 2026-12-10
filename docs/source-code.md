# OBS Bridge source code

[Magyar változat](forraskod.md) · English version

This document is for people who want to fix or extend the program. It describes the structure, the packages, the main flows and how to add new features.

Usage is described in the [README](../README.en.md). The requirements ([spec.md](../spec.md)) and the design decisions D1–D37 ([dontesek.md](dontesek.md)) are available in Hungarian only.

> Code comments, error messages, log messages and UI texts are in Hungarian by project convention (see section 10). Identifiers are in English.

---

## 1. Overview

```
Browser ──HTTPS REST (/api/*)──> Go server ──goobs (obs-websocket v5)──> OBS (other computer)
        <──SSE (/api/events)────           <──OBS events─────────────
```

- **Language and dependencies:**
  - Go 1.23;
  - `github.com/andreykaipov/goobs` – obs-websocket client;
  - `golang.org/x/crypto` – bcrypt;
  - `golang.org/x/sys` – DPAPI, service, locking.
- **Platform:** Windows only. `secret`, the locking in `applog` and the `service` package live in `_windows.go` files.
- **Single binary:** the web interface files are embedded with `embed.FS`; the interface has no build step.
- **State management:**
  - the server keeps a cache of the OBS state (`obs.Client`);
  - the browser receives the **complete** JSON snapshot of it, first on connect and then on every change (SSE);
  - the browser never talks to OBS directly.
- **Commands:** REST calls specify a *target state* (e.g. `start`/`stop`, `muted: true`), not a toggle. If OBS is already in the requested state, no request is sent.

### Components

The user-level network overview and the connection flow are described in the [README](../README.en.md#system-architecture). The diagram below shows the packages inside the program and how they relate.

```mermaid
flowchart TB
    subgraph CL["Browser (client)"]
        APP["app.js / settings.js / login.js"]
    end

    subgraph EXE["obs_bridge.exe"]
        MAIN["main.go<br/>commands, startup sequence"]
        SVC["internal/service<br/>Windows service"]
        SRV["internal/server<br/>REST, SSE, sessions, settings"]
        WEB["web/static<br/>embedded web interface"]
        OBSC["internal/obs<br/>Client: connection and state cache"]
        AUTH["internal/auth<br/>password, sessions"]
        CFG["internal/config<br/>config.json"]
        SEC["internal/secret<br/>DPAPI"]
        TLS["internal/tlscert<br/>certificate"]
        LOG["internal/applog<br/>log, lock"]
    end

    OBS["OBS<br/>obs-websocket v5"]
    DIR[("Data folder")]

    APP -- "HTTPS REST /api/*" --> SRV
    SRV -- "SSE /api/events" --> APP
    SRV -- "files" --> WEB
    SRV -- "commands, State(), Subscribe()" --> OBSC
    OBSC <-- "goobs WebSocket:<br/>requests and events" --> OBS
    SRV --> AUTH
    SRV --> CFG
    SRV --> SEC
    MAIN --> SVC
    MAIN --> LOG
    MAIN --> CFG
    MAIN --> TLS
    MAIN --> AUTH
    MAIN --> SRV
    MAIN --> OBSC
    CFG --> DIR
    AUTH --> DIR
    TLS --> DIR
    LOG --> DIR
```

- **Clients only talk to the `internal/server` package.** Only `internal/obs` communicates with OBS.
- **The two layers are connected in two ways:**
  - **commands:** the server calls methods of `Client`, e.g. `SelectScene`;
  - **notification:** the server subscribes to changes of `Client` (`Subscribe`), and on a signal it sends out a copy of `State()`.
- **`main.go` wires everything together:** the startup sequence is described in section 2.

### Directory layout

| Path | Role |
|---|---|
| `main.go` | entry point: command parsing, startup sequence, HTTP server |
| `startup_test.go` | startup and command tests that run the built exe |
| `internal/obs` | connection to OBS, state cache, OBS commands |
| `internal/obs/obstest` | fake obs-websocket server for the tests |
| `internal/server` | HTTP routes, session checks, SSE, settings API |
| `internal/auth` | password hash, first password generation, sessions |
| `internal/config` | loading and saving `config.json` (atomic writes) |
| `internal/secret` | encrypting the OBS password with machine-scope DPAPI |
| `internal/tlscert` | self-signed or custom HTTPS certificate |
| `internal/applog` | rotated log file, lock file, writability check |
| `internal/service` | `install`/`uninstall`/`start`/`stop`, running as a service |
| `web/embed.go`, `web/static` | the embedded web interface (HTML, JS, CSS) |
| `tools/screenshots` | generates the documentation screenshots (with the `screenshots` build tag) |
| `docs/images` | the documentation screenshots |

---

## 2. Entry point: `main.go`

### Commands

`main` exits with the result of `mainCode(args)`:

1. `service.Parse` interprets the argument.
   - For an unknown command it prints the usage help; exit code 2.
2. The `install`, `uninstall`, `start` and `stop` commands are executed by `manage`.
   - It checks for administrator rights first, so that nothing is modified without them.
   - On error the exit code is 1.
3. If the program was started by the Service Control Manager (`service.IsService()`), `service.Run` runs `run(ctx, false)`; the log then goes to the file only.
4. Otherwise console mode: `signal.NotifyContext` (Ctrl+C), then `run(ctx, true)`.

### Startup sequence: `run(parent, console)`

The order is deliberate. A failure in any step gives a non-zero exit code.

1. **`dataDir()`** – the folder of the exe. If resolving symbolic links fails, the original path is kept.
2. **`applog.AcquireLock`** – opens the lock file (`obs_bridge.lock`) exclusively.
   - This must come first: that way a second instance modifies no file at all.
   - `ErrLocked` → "an instance is already running"; `ErrNotWritable` → the `notWritable` message (it names the folder and suggests `C:\obs_bridge`).
3. **`applog.CheckWritable`** – creates and deletes a temporary file.
4. **Log file** (`applog.Open`).
   - The default `slog` handler writes to the file; in console mode also to the console through an `io.MultiWriter`.
   - The file is the first writer, so a console error does not prevent writing to the file.
   - A `defer` writes a possible error to the file **before the log is closed**, and wraps it in `loggedError` so that `main` does not log it twice.
5. **`config.Load`** – stops on invalid JSON and does not overwrite the file.
6. **`tlscert.Load`** – custom or self-signed certificate.
7. **`auth.EnsurePassword`** – if there is no interface password, it generates one and logs it at `WARN` level. This is the only password that may appear in the log.
8. **`auth.LoadSessions`**.
9. **OBS client:** `obs.NewWithTarget(server.OBSTarget(cfg))`, with `Run(ctx)` in a separate goroutine.
10. **HTTP server:** `server.New(...)`, TLS 1.2+, `BaseContext` = ctx, so that SSE streams are also closed on shutdown.
11. **Shutdown:** when ctx is cancelled, `srv.Shutdown` with a 5-second deadline. A `defer` also waits for the OBS client to stop.

---

## 3. `internal/obs` – the OBS connection and the state

The central type of the package is `Client`. It keeps a cache protected by a mutex (`mu`):
- scenes, the live and preview scenes, Studio Mode;
- outputs (stream, recording);
- audio sources;
- the items of the edited scene;
- the hidden UUIDs.

### Files

| File | Contents |
|---|---|
| `client.go` | types (`State`, `Scene`, `Target`, `ErrorCode`), errors, `State()`, scene switching, transition, subscription, `SetHidden` |
| `conn.go` | the reconnecting `Run` loop, `connect`, version check, `handleEvent` (OBS events) |
| `outputs.go` | stream and recording: start, stop, pause, duration, file name |
| `inputs.go` | audio sources: list, mute, volume |
| `items.go` | the items of the edited scene, including groups; visibility |

### Connection lifecycle (`conn.go`)

```
Run(ctx):
  loop:
    if the target is unusable (no address / password cannot be decrypted)
        → state: not_configured / password_undecryptable; wait for a new target (reconfig) or ctx
    connect(target)
      success → wait for: connection end (retry immediately) | reconfig (disconnect, retry) | ctx (Close, return)
      failure → wait for: backoff (MinBackoff, doubled, at most MaxBackoff) | reconfig (backoff reset) | ctx
```

Steps of `connect(target)`:
1. `goobs.New` (with the password, a discarding internal logger and a timeout).
2. On failure `classifyConnectError` decides: a WebSocket close with code 4009 → `auth_failed`, anything else → `unreachable`.
3. `checkVersion` – at least obs-websocket 5.3.0 (`MinWebSocketVersion`), otherwise `unsupported_version`.
4. It starts the event listener goroutine. This calls `handleEvent`; when the connection ends it calls `setDisconnected` and closes the `done` channel.
5. It **first** fetches the complete state: `refresh` (scenes, Studio Mode), `refreshInputs`, `refreshItems`, `syncOutputs`. **Only then** does it set `c.conn`. This way the interface never sees a "connected but empty" state.
6. `go c.syncLoop(...)` – while an output is active, it syncs the duration every `SyncInterval` (10 s).

`SetTarget` (new OBS address or password) signals `Run` on the `reconfig` channel, which disconnects and reconnects immediately.

#### Connection states

```mermaid
stateDiagram-v2
    state "Nothing to connect with<br/>not_configured / password_undecryptable" as NC
    state "Connecting<br/>connecting" as CO
    state "Connected<br/>connected = true" as OK
    state "Waiting before retry<br/>unreachable / auth_failed / unsupported_version" as WT

    [*] --> NC: no OBS address, or the password cannot be decrypted
    [*] --> CO: there is a valid target
    NC --> CO: SetTarget (settings saved)
    CO --> OK: authentication, version and full state OK
    CO --> WT: error
    WT --> CO: wait elapsed (2, 4, 8 … at most 30 s)
    WT --> CO: SetTarget (wait is reset)
    OK --> CO: dropped (disconnected), immediate retry
    OK --> CO: SetTarget (disconnect, then again)
    OK --> [*]: ctx cancelled (shutdown)
```

- The reason for the state is given by `ErrorCode`, which the interface shows in the red bar. The diagram also shows the code names.
- When the `Run` loop leaves the `Connected` state, it makes the first attempt immediately. It only waits, longer and longer, after failed attempts.

#### Connection message flow

```mermaid
sequenceDiagram
    participant R as Client.Run
    participant C as Client.connect
    participant G as goobs
    participant O as OBS
    R->>C: connect(target)
    C->>G: goobs.New(address, password, timeout)
    G->>O: WebSocket connection
    O-->>G: Hello (challenge, salt)
    G->>O: Identify (hash built from password and salt, then the challenge)
    alt wrong password
        O-->>G: close with code 4009
        G-->>C: error
        C-->>R: auth_failed
    else OK
        O-->>G: Identified
        C->>O: GetVersion
        Note over C: obs-websocket at least 5.3.0, otherwise unsupported_version
        C->>G: Listen(handleEvent) in a separate goroutine
        C->>O: GetStudioModeEnabled, GetSceneList
        C->>O: GetInputList, then GetInputVolume and GetInputMute per input
        C->>O: GetSceneItemList, GetGroupSceneItemList per group
        C->>O: GetStreamStatus, GetRecordStatus
        Note over C: only now: c.conn = connection, notify()
        C-->>R: done channel
        loop while the connection is alive
            O-)G: events
            G-)C: handleEvent
        end
        G-->>C: Listen returns
        Note over C: setDisconnected, close(done)
        C-->>R: done closed, reconnect
    end
```

- **The event listener goroutine starts before the initial queries,** so events arriving in the meantime are not lost.
- **The `c.conn` field is only set after the full fetch;** until then `State()` reports "not connected".

### State and notification

- **`State()`** returns a copy, so the caller cannot reach the internal slices.
  - Without a connection the lists are empty, and `Error`/`ErrorCode` give the reason.
  - The preview scene is only included in Studio Mode.
  - `outputCache.duration(now)` adds the time elapsed since the last measured duration; it does not advance for a paused recording.
  - Hidden scenes and sources get the `Hidden: true` flag; filtering happens in the interface.
- **`Subscribe()`** returns a buffered channel with capacity 1.
  - `notify()` never blocks: if a signal is already pending, it does not send another.
  - After a signal the subscriber reads `State()`, so a slow client does not hold up the others, and always gets the latest state.
  - `Notify()` can also be triggered from outside; the server uses it when the configuration changes.

### Event handling: `handleEvent`

New OBS events must be handled here. The pattern:
- **If the event carries all the data**, it updates the cache directly. Examples: `CurrentProgramSceneChanged`, `InputMuteStateChanged`, `SceneItemEnableStateChanged`.
- **If it does not**, it fetches the relevant list again:
  - `SceneCreated`/`SceneRemoved` → `Refresh`;
  - `InputCreated` → `refreshInputsFromEvent`, because only a query reveals whether the input has audio;
  - `SceneItemCreated`/`Removed`/`ListReindexed` → `refreshItemsFromEvent`.
- **If the edited scene may have changed** (live or preview scene, Studio Mode), `refreshItemsIfEditedChanged` replaces the item list.

### Commands and errors

Every public command (`SelectScene`, `Transition`, `SetOutput`, `SetRecordPause`, `SetInputMute`, `SetInputVolume`, `SetItemEnabled`) uses the `current()` connection; without one it returns `ErrNotConnected`.

- **`SelectScene`** first fetches the scenes and Studio Mode fresh. In Studio Mode it sets the preview (`SetCurrentPreviewScene`), otherwise the live scene.
- **`Transition`** only works in Studio Mode, otherwise `ErrStudioModeOff`.
- **`SetOutput`** syncs first; if the output is already in the requested state, it sends no request.
- **`SetRecordPause`** returns `ErrRecordNotActive` when no recording is running.
- **`SetInputVolume`** only accepts −100…0 dB (`ErrInvalidVolume`). OBS's −∞ value is turned into −100 by `clampDb`, because JSON cannot represent it.
- **`SetItemEnabled`:**
  - for an item inside a group it addresses the group by **name** (`WithSceneName`), otherwise by the scene UUID;
  - for an unknown item it refreshes once first, and only then returns `ErrUnknownItem`. Audio sources (`checkInput`) work the same way.
- **A rejection by OBS** becomes a `RequestError`.
- **A goobs error containing "disconnected"** is translated by `requestErr` to `ErrNotConnected`.

### Order of scene items

- OBS indexes items from bottom to top, while the interface shows them top to bottom; `sortedItems` reverses the order.
- Items of a group come directly after the group, with the `Group` field set.
- Nested scenes are not expanded.
- In events about items inside a group, OBS reports the group as the scene. `handleItemEnableEvent` uses this to recognise a group item.

---

## 4. `internal/obs/obstest` – the fake OBS

A WebSocket server that imitates the obs-websocket v5 protocol.

- **Authentication:** challenge/salt based; with a wrong password it closes the connection with code 4009.
- **Requests and events:** `respond` answers requests; the events they cause are produced by `eventsFor` and sent **after the response**, like the real OBS does.
- **Test helpers:**
  - scenes: `SetScenes`, `SwitchProgramScene`, `RenameScene`, `AddScene`;
  - Studio Mode and outputs: `SetStudioMode`, `StartOutput`, `SetOutputDuration`, `ChangeRecordFile`;
  - audio and items: `SetInputs`, `ChangeInputVolume`, `SetSceneItems`, `ItemEnabled`;
  - events and failures: `Emit`, `Fail`;
  - inspection: `Requests`, `RequestsOf` (to look at the received requests);
  - start and stop: `Stop`, `Start` (for reconnection tests, on the same address).
- **For an unknown request** it answers with code 204 (`UnknownRequestType`).

**When adding support for a new OBS request, this must be extended too**, otherwise the client gets an error in the tests.

---

## 5. `internal/server` – the HTTP layer

### Structure

- **`Server.ServeHTTP`:** for every request other than GET/HEAD/OPTIONS, `requireJSONBody` runs first; without `Content-Type: application/json` the response is 415. This also protects against CSRF: such a request cannot be sent from a plain form, and the cookie is `SameSite=Strict`.
- **Routing:** `http.ServeMux` with Go 1.22+ patterns (`"POST /api/scene"`).
- **Protected routes:** they sit behind `requireSession`. With an invalid session, routes under `/api/` answer 401 and pages redirect to `/login`. If the session was extended, the cookie is renewed as well.
- **Configuration:** under `mu`, `Server` keeps the current configuration (`cfg`) and the one from startup (`running`).

### Routes

| Route | Handler | Note |
|---|---|---|
| `GET /login`, `POST /login`, `POST /logout` | `auth.go` | public |
| `GET /style.css`, `GET /login.js` | file server | public (for the login page) |
| `GET /api/state` | `handleState` | the complete state |
| `GET /api/events` | `events.go` | SSE: `event: state`, keepalive every 20 s |
| `POST /api/scene` | `handleScene` | `{"sceneUuid"}` |
| `POST /api/transition` | `handleTransition` | `{}` |
| `POST /api/stream`, `POST /api/record` | `outputHandler` | `{"action": "start"\|"stop"}`; for recording also `"pause"\|"resume"` |
| `POST /api/input/mute` | `handleInputMute` | `{"inputUuid", "muted"}` |
| `POST /api/input/volume` | `handleInputVolume` | `{"inputUuid", "volumeDb"}` |
| `POST /api/sceneitem` | `handleSceneItem` | `{"sceneUuid", "groupName"?, "sceneItemId", "enabled"}` |
| `GET /api/settings`, `PUT /api/settings` | `settings.go` | the PUT is partial |
| `POST /api/settings/password` | `handlePasswordChange` | `{"currentPassword", "newPassword"}` |
| `GET /beallitasok` | `page("settings.html")` | the Settings page |
| `GET /` | file server | `index.html`, `app.js`, etc. |

The response to a successful command is the fresh state, so the interface updates even if the SSE event is late.

### Live updates: from the OBS event to the browser

Example: someone switches the live scene in OBS, and two browsers are open.

```mermaid
sequenceDiagram
    participant O as OBS
    participant L as Listen goroutine
    participant C as obs.Client
    participant H1 as SSE handler (browser 1)
    participant H2 as SSE handler (browser 2)
    participant K1 as Browser 1
    participant K2 as Browser 2
    O-)L: CurrentProgramSceneChanged
    L->>C: handleEvent, then setProgram(uuid)
    Note over C: cache updated under mu
    C->>C: refreshItemsIfEditedChanged
    C-)H1: notify (signal on the channel, non-blocking)
    C-)H2: notify
    H1->>C: State() + restartRequired
    H1-->>K1: event: state (complete JSON)
    H2->>C: State() + restartRequired
    H2-->>K2: event: state (complete JSON)
    K1->>K1: render(state)
    K2->>K2: render(state)
```

- **Every open browser has its own SSE handler** (`handleEvents`), which waits for a signal on the 1-element channel from `Subscribe()`.
- **Thanks to coalescing, a slow client causes no problem.** If several changes follow each other quickly, the signals are merged, and with the next `State()` call the handler already sends the latest state. This is why the complete state is always sent, not the changes.
- **Commands follow the same path.** When a command comes from the interface (e.g. `POST /api/scene`), the requesting browser gets the new state immediately in the HTTP response, and the other browsers get it through the OBS event, along the path above.

### Request decoding and errors

- **`decodeJSON`:** a 64 KB limit and `DisallowUnknownFields`, so a misspelled field name gives 400. Required fields are pointers (`*bool`, `*int`) so that a missing field can be detected.
- **`writeOBSError`** maps the errors of `obs` to HTTP status codes:

| Error | Status |
|---|---|
| `ErrNotConnected` | 503 |
| `ErrInvalidAction`, `ErrInvalidVolume` | 400 |
| `ErrUnknownScene`, `ErrUnknownInput`, `ErrUnknownItem` | 404 |
| `ErrStudioModeOff`, `ErrRecordNotActive` | 409 |
| `RequestError` (rejected by OBS) | 502 |
| anything else | 500 (logged) |

- **Error response:** always `{"error": "<Hungarian message>"}`.

### State: `apiState`

`/api/state` and SSE send the result of `Server.state()`. This is `obs.State` embedded, plus `restartRequired`: true if the saved port or certificate differs from the running one (`running`).

### Settings: `settings.go`

- **`OBSTarget(cfg)`** builds the OBS target from the configuration. It decrypts the DPAPI password; if that fails, it sets `PasswordUndecryptable`, and the client does not try to connect.
- **`GET /api/settings`:** never returns the password, only the `obsPasswordSet` flag.
- **`PUT /api/settings` (`settingsUpdate`):** every field is optional; only the given ones change.
  - OBS address: `host:port` validation (`validateHostPort`); password: empty means the old one is kept. A change in either calls `SetTarget`, i.e. reconnects immediately.
  - Port: 1–65535 (`config.ValidPort`).
  - Certificate: only a loadable custom certificate is saved (`tlscert.LoadCustom`), otherwise the next start would fail.
  - Hide lists: `cleanUUIDs` removes empty and duplicate entries. Unknown UUIDs may remain.
  - After saving it calls `obs.SetHidden`, which notifies subscribers, so `restartRequired` is updated immediately too.
- **Password change:**
  - wrong current password: 403;
  - new password shorter than 8 characters: 400;
  - on success `Sessions.DeleteAllExcept` deletes every session except the one making the change.

---

## 6. Smaller packages

### `internal/config`

- **`Config`:** `Version`, `Port`, `TLS{CertFile, KeyFile}`, `OBS{Address, PasswordDPAPI}`, `UI{PasswordBcrypt, HiddenScenes, HiddenInputs}`.
- **`Load`:**
  - if the file does not exist, it creates it with default values;
  - on invalid JSON, an unknown version or an invalid port it returns an error and leaves the file untouched.
- **`Save` / `WriteFileAtomic`:** writes to a temporary file, calls `Sync`, then renames it, so an interrupted write cannot corrupt the configuration.
- **Adding a configuration field:** add it to `Config`, then to `settingsResponse`/`settingsUpdate` as needed. If the change is not backward compatible, increase `CurrentVersion` as well.

### `internal/auth`

- **`password.go`:**
  - bcrypt (cost 12);
  - `GeneratePassword`: 16 characters, letters and digits;
  - `EnsurePassword`: generates a password on first start and saves its hash.
- **`session.go`:**
  - tokens are kept only as SHA-256 hashes, in memory and in `sessions.json`;
  - 30-day sliding expiry;
  - `Touch` writes to the file at most once an hour (`persistInterval`);
  - expired sessions are removed on load.

### `internal/secret`

`Encrypt`/`Decrypt` use `CryptProtectData` with:
- `CRYPTPROTECT_LOCAL_MACHINE`, i.e. machine scope: both the manual run and the LocalService service can read it;
- `UI_FORBIDDEN`;
- a custom entropy value;
- base64 encoding.

On another computer decryption returns `ErrUndecryptable`.

### `internal/tlscert`

- **`Load(dir, tls)`:** with a custom certificate it calls `LoadCustom`, otherwise `LoadOrCreate`.
- **`LoadOrCreate`:** a self-signed ECDSA P-256 certificate valid for 10 years. The subject alternative names (SAN) are `localhost`, the host name and the computer's IP addresses.
- **`Resolve`:** interprets a relative path relative to the data folder.

### `internal/applog`

- **`Rotator`:** an `io.Writer`. If the next write would exceed the limit, it renames `log` → `.1` → `.2` → `.3` and deletes the oldest. Defaults: 5 MB, 3 old files.
- **`AcquireLock`:** `CreateFile` without sharing (`share = 0`).
  - A second open gets `ERROR_SHARING_VIOLATION`, which becomes `ErrLocked`; the file is not modified.
  - On access denied it returns `ErrNotWritable`.
  - The lock is released automatically when the process exits.
- **`CheckWritable`:** tries to write a temporary file.

### `internal/service`

- **`command.go`:** `Parse` and `Usage`; platform independent.
- **`service_windows.go`:**
  - **`Install`** can be run again:
    - creates the service, or updates it if it already exists;
    - `NT AUTHORITY\LocalService` account, `StartAutomatic` + `DelayedAutoStart`;
    - recovery actions: 5 / 10 / 30 s, and `SetRecoveryActionsOnNonCrashFailures(true)`, so that exiting with an error code also triggers a restart;
    - `icacls … /grant *S-1-5-19:(OI)(CI)M` on the data folder;
    - `netsh advfirewall` rule: deleted, then added again for the current port, `profile=private,domain`.
  - **`Uninstall`:** stops and deletes the service, removes the firewall rule and the folder permission; the data files stay.
  - **`Start` / `Stop`:** wait up to 30 s for the requested state.
  - **`Run` and `handler.Execute`:**
    - `run(ctx)` runs in a separate goroutine;
    - on a Stop/Shutdown request the ctx is cancelled, and it waits for a clean shutdown;
    - if `run` ends on its own (e.g. a startup error), the service exits with service-specific code 1, so Windows restarts it.
  - **`Exists`:** opens the Service Control Manager with query rights only; used by the tests that run without administrator rights.

---

## 7. The web interface: `web/static`

Vanilla HTML/JS/CSS, with no framework and no build step. The `Static()` function in `web/embed.go` provides the `fs.FS`.

| File | Contents |
|---|---|
| `login.html`, `login.js` | login (`POST /login`) |
| `index.html`, `app.js` | control page |
| `settings.html`, `settings.js` | Settings page |
| `style.css` | shared dark theme (CSS variables: `--live`, `--ok`, `--panel`, etc.) |

### `app.js`

- **State:** a single `state` object, always the last state received from the server. `render(state)` redraws everything from it.
- **Live updates:**
  - `EventSource("/api/events")`;
  - if the stream closed for good, it calls `/api/state` to check for a 401 (then it redirects to the login page), otherwise it reconnects after 3 s.
- **Duration:** it advances `durationMs` relative to the moment of arrival (`performance.now()`), so it can tick every second without server requests.
- **Interface:**
  - stream and recording cards: `confirm()` before stopping, pause/resume without confirmation;
  - scene buttons: live and preview marking; hidden scenes are left out;
  - items: switches. On error they revert to the real state.
- **Audio:**
  - rows are reused by UUID, so the slider being dragged is not lost;
  - while dragging, incoming state does not overwrite the slider (`dragging`);
  - at most 10 requests per second are sent, and the final value on release.
- **If there is no OBS address** (`errorCode === "not_configured"`), it redirects to the Settings page.

### `settings.js`

- Four independent forms: OBS connection, hiding, password, port and certificate. Each sends only its own fields to the partial `PUT /api/settings`. The shared `submitForm` handles disabling the button and showing error messages.
- The hide list is built from the scenes and sources in the live state. Saved UUIDs that no longer exist are shown too, so they are not lost when saving. Incoming updates do not overwrite the user's selections (`hiddenDirty`).

---

## 8. Tests

```
go test ./...                              # everything
go test ./internal/server -run TestInput   # one group
go test -race ./internal/obs ./internal/server
```

| Location | What it checks |
|---|---|
| `internal/obs/conn_test.go` | reconnection, notification on disconnect, shutdown |
| `internal/server/*_test.go` | the whole HTTP layer with the fake OBS: scenes, Studio Mode, outputs, recording, audio, items, SSE, settings, hiding, password change, port |
| `internal/auth`, `config`, `secret`, `tlscert`, `applog`, `service` | unit tests |
| `startup_test.go` | builds the exe (`TestMain`) and runs it in temporary folders: folder not writable (using an `icacls` deny), second instance, invalid configuration, missing custom certificate, token in the log, unknown command, `install` without administrator rights |

### Documentation screenshots

```
go test -tags screenshots ./tools/screenshots -v
```

After the interface changes, the `tools/screenshots` package regenerates the images in `docs/images` with one command. The usual `go test ./...` does not run it, because it requires the `screenshots` build tag.

How it works:
1. **Building the program.** It fills the fake OBS with realistic sample data (scenes, groups, audio sources, a running stream and recording). It then builds the bridge with the same code as `main.go`.
2. **Starting the browser.** It starts a headless (windowless) Microsoft Edge and drives it over the Chrome DevTools protocol. For this it uses the existing `gorilla/websocket` dependency; no new dependency is needed.
3. **Taking the screenshots.** It sets the session cookie, opens the pages in phone (390 px, 2× resolution) and desktop (1280 px) views, waits for the content and saves a full-page image.
4. **The illustrative address.** In the images it replaces the fake OBS's random local address with the illustrative address `192.168.1.10:4455`; this only affects what is displayed.

To add a new image, add another navigate + `waitFor` + `shot` step to `screenshots_test.go`, and a reference in the READMEs.

Important test helpers (`internal/server`):
- `setupLive(t, configure...)` – fake OBS, a running client with short backoff, and a logged-in test server;
- `waitState` / `openEvents().waitFor` – wait for a state, from `/api/state` or from SSE;
- `postJSON`, `putSettings`, `getState`, `login`.

The tests do not run as administrator; the real service installation and a real OBS have to be tried manually (see the manual checklist of T14 in `tickets.md`, in Hungarian).

---

## 9. How to extend

### A new OBS feature (e.g. a new control)

1. **`internal/obs`:**
   - a new field in `Client` and in `State`;
   - fetch it in `connect`, before `c.conn` is set;
   - handle its events in `handleEvent`;
   - a public command method that returns `requestErr` on failure;
   - a new error variable if needed.
2. **`internal/obs/obstest`:** imitate the request and the event, add a test helper.
3. **`internal/server`:**
   - a route in `New`, behind `requireSession`;
   - a handler using `decodeJSON`, responding with `s.state()`;
   - add the new error to `writeOBSError`.
4. **`web/static`:** an HTML section, a drawing function called from `render`, and a `fetch` POST with JSON.
5. **Tests:** `internal/server/<feature>_test.go` using `setupLive`.
6. **Documentation:** the Állapot (Status) section of `CLAUDE.md`, and `docs/dontesek.md` for a new decision.

### A new setting

`config.Config` → `settingsResponse` and `settingsUpdate` (pointer field) → validation in `handlePutSettings` → a new form or field in `settings.html`/`settings.js`. If it only takes effect after a restart, extend the condition in `restartRequiredLocked` as well.

---

## 10. Conventions

- **Language:** comments, error messages, log messages and UI texts are in Hungarian. Identifiers are in English, following Go conventions.
- **Logging:** `log/slog` with Hungarian keys (`"hiba"` = error, `"cím"` = address). No password, token or hash may be logged, except the first generated password.
- **Identification:** scenes and audio sources by UUID, never by name. Exception: items inside a group, because OBS addresses the group by its name.
- **Formatting:** `gofmt`. Web files use LF line endings.
- **Dependencies:** the `go 1.23.3` line in `go.mod` must not be raised. `go get … @latest` may raise it, which is why the dependency versions are pinned.
