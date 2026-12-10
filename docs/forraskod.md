# Az OBS Bridge forráskódja

Magyar változat · [English version](source-code.md)

Ez a leírás azoknak szól, akik a programot javítani vagy bővíteni szeretnék. Bemutatja a felépítést, a csomagokat, a fontosabb folyamatokat és a bővítés menetét.

A használatról a [README](../README.md), a követelményekről a [spec.md](../spec.md), a tervezési döntésekről (D1–D37) a [dontesek.md](dontesek.md) szól.

---

## 1. Áttekintés

```
Böngésző ──HTTPS REST (/api/*)──> Go szerver ──goobs (obs-websocket v5)──> OBS (másik gép)
         <──SSE (/api/events)────            <──OBS események────────────
```

- **Nyelv és függőségek:**
  - Go 1.23;
  - `github.com/andreykaipov/goobs` – obs-websocket kliens;
  - `golang.org/x/crypto` – bcrypt;
  - `golang.org/x/sys` – DPAPI, szolgáltatás, zárolás.
- **Platform:** csak Windows. A `secret` és az `applog` zárolása, valamint a `service` csomag `_windows.go` fájlokban van.
- **Egyetlen bináris:** a webfelület fájljai `embed.FS`-sel be vannak ágyazva; nincs build lépés a felülethez.
- **Állapotkezelés:**
  - a szerver az OBS-ből egy gyorsítótárat tart fenn (`obs.Client`);
  - a böngésző ennek a **teljes** JSON-képét kapja, az elején és minden változáskor (SSE);
  - a böngésző soha nem kérdezi közvetlenül az OBS-t.
- **Parancsok:** a REST hívások *célállapotot* adnak meg (pl. `start`/`stop`, `muted: true`), nem kapcsolót. Ha az OBS már a kért állapotban van, nem megy ki kérés.

### Komponensek

A felhasználói szintű hálózati képet és a kapcsolódás menetét a [README](../README.md#a-rendszer-felépítése) mutatja be. Az alábbi ábra a programon belüli csomagokat és a köztük lévő kapcsolatokat mutatja.

```mermaid
flowchart TB
    subgraph KL["Böngésző (kliens)"]
        APP["app.js / settings.js / login.js"]
    end

    subgraph EXE["obs_bridge.exe"]
        MAIN["main.go<br/>parancsok, indítási sorrend"]
        SVC["internal/service<br/>Windows szolgáltatás"]
        SRV["internal/server<br/>REST, SSE, munkamenet, beállítások"]
        WEB["web/static<br/>beágyazott felület"]
        OBSC["internal/obs<br/>Client: kapcsolat és állapot-gyorsítótár"]
        AUTH["internal/auth<br/>jelszó, munkamenetek"]
        CFG["internal/config<br/>config.json"]
        SEC["internal/secret<br/>DPAPI"]
        TLS["internal/tlscert<br/>tanúsítvány"]
        LOG["internal/applog<br/>napló, zár"]
    end

    OBS["OBS<br/>obs-websocket v5"]
    DIR[("Adatmappa")]

    APP -- "HTTPS REST /api/*" --> SRV
    SRV -- "SSE /api/events" --> APP
    SRV -- "fájlok" --> WEB
    SRV -- "parancsok, State(), Subscribe()" --> OBSC
    OBSC <-- "goobs WebSocket:<br/>kérések és események" --> OBS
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

- **A kliensek csak az `internal/server` csomaggal beszélnek.** Az OBS-sel kizárólag az `internal/obs` kommunikál.
- **A két réteget két kapcsolat köti össze:**
  - **parancsok:** a szerver a `Client` metódusait hívja, pl. `SelectScene`;
  - **értesítés:** a szerver feliratkozik a `Client` változásaira (`Subscribe`), és jelzéskor a `State()` másolatát küldi ki.
- **A `main.go` rakja össze az egészet:** az indítási sorrendet a 2. fejezet írja le.

### Könyvtárszerkezet

| Útvonal | Szerep |
|---|---|
| `main.go` | belépési pont: parancsfeldolgozás, indítási sorrend, HTTP szerver |
| `startup_test.go` | a lefordított exe-t futtató indítási és parancstesztek |
| `internal/obs` | kapcsolat az OBS-hez, állapot-gyorsítótár, OBS parancsok |
| `internal/obs/obstest` | hamis obs-websocket szerver a tesztekhez |
| `internal/server` | HTTP útvonalak, munkamenet-ellenőrzés, SSE, beállítások API |
| `internal/auth` | jelszó-hash, első jelszó generálása, munkamenetek |
| `internal/config` | `config.json` betöltése, mentése (atomikus írás) |
| `internal/secret` | OBS jelszó titkosítása gépszintű DPAPI-val |
| `internal/tlscert` | önaláírt vagy saját HTTPS tanúsítvány |
| `internal/applog` | forgatott naplófájl, zároló fájl, írhatóság-ellenőrzés |
| `internal/service` | `install`/`uninstall`/`start`/`stop`, szolgáltatásként futás |
| `web/embed.go`, `web/static` | a beágyazott felület (HTML, JS, CSS) |
| `tools/screenshots` | a dokumentáció képernyőképeinek elkészítése (`screenshots` build taggel) |
| `docs/images` | a dokumentáció képernyőképei |

---

## 2. Belépési pont: `main.go`

### Parancsok

A `main` a `mainCode(args)` eredményével lép ki:

1. A `service.Parse` értelmezi az argumentumot.
   - Ismeretlen parancsra kiírja a használati útmutatót, a kilépési kód 2.
2. Az `install`, `uninstall`, `start` és `stop` parancsot a `manage` hajtja végre.
   - Előbb ellenőrzi a rendszergazdai jogot, hogy jog nélkül semmit ne módosítson.
   - Hibánál a kilépési kód 1.
3. Ha a szolgáltatáskezelő indította (`service.IsService()`), a `service.Run` futtatja a `run(ctx, false)` függvényt; a napló ilyenkor csak fájlba megy.
4. Egyébként konzolos mód: `signal.NotifyContext` (Ctrl+C), és `run(ctx, true)`.

### Indítási sorrend: `run(parent, console)`

A sorrend szándékos, minden lépés hibája nem nulla kilépési kódot ad.

1. **`dataDir()`** – az exe mappája. Ha a szimbolikus linkek feloldása nem sikerül, marad az eredeti útvonal.
2. **`applog.AcquireLock`** – a zároló fájl (`obs_bridge.lock`) kizárólagos megnyitása.
   - Ennek kell az elsőnek lennie: a második példány így semmilyen fájlt nem módosít.
   - `ErrLocked` → „már fut egy példány”; `ErrNotWritable` → `notWritable` üzenet (megnevezi a mappát, és a `C:\obs_bridge` helyet javasolja).
3. **`applog.CheckWritable`** – ideiglenes fájl létrehozása és törlése.
4. **Naplófájl** (`applog.Open`).
   - Az `slog` alapértelmezett kezelője a fájlba ír; konzolos módban `io.MultiWriter`-rel a konzolra is.
   - A fájl az első író, így a konzol hibája nem akadályozza a fájlba írást.
   - Egy `defer` az esetleges hibát **még a napló lezárása előtt** a fájlba írja, és `loggedError`-ba csomagolja, hogy a `main` ne naplózza kétszer.
5. **`config.Load`** – hibás JSON-nál leáll, a fájlt nem írja felül.
6. **`tlscert.Load`** – saját vagy önaláírt tanúsítvány.
7. **`auth.EnsurePassword`** – ha nincs felületi jelszó, generál egyet, és `WARN` szinten naplózza. Ez az egyetlen jelszó, amely a naplóba kerülhet.
8. **`auth.LoadSessions`**.
9. **OBS kliens:** `obs.NewWithTarget(server.OBSTarget(cfg))`, és `Run(ctx)` külön gorutinban.
10. **HTTP szerver:** `server.New(...)`, TLS 1.2+, `BaseContext` = ctx, így leállításkor az SSE folyamok is lezárulnak.
11. **Leállás:** a ctx megszűnésekor `srv.Shutdown` 5 mp-es határidővel. A `defer` megvárja az OBS kliens leállását is.

---

## 3. `internal/obs` – az OBS kapcsolat és az állapot

A csomag központi típusa a `Client`. Egy mutexszel (`mu`) védett gyorsítótárat tart:
- jelenetek, élő és előnézeti jelenet, Stúdió mód;
- kimenetek (stream, felvétel);
- audio források;
- a szerkesztett jelenet elemei;
- az elrejtett UUID-k.

### Fájlok

| Fájl | Tartalom |
|---|---|
| `client.go` | típusok (`State`, `Scene`, `Target`, `ErrorCode`), hibák, `State()`, jelenetváltás, átmenet, feliratkozás, `SetHidden` |
| `conn.go` | `Run` újracsatlakozó ciklus, `connect`, verzióellenőrzés, `handleEvent` (OBS események) |
| `outputs.go` | stream és felvétel: indítás, leállítás, szünet, időtartam, fájlnév |
| `inputs.go` | audio források: lista, némítás, hangerő |
| `items.go` | a szerkesztett jelenet elemei, csoportokkal; láthatóság |

### A kapcsolat életciklusa (`conn.go`)

```
Run(ctx):
  ciklus:
    ha a célban hiba van (nincs cím / visszafejthetetlen jelszó)
        → állapot: not_configured / password_undecryptable; vár új célra (reconfig) vagy ctx-re
    connect(target)
      siker → vár: kapcsolat vége (azonnal újra) | reconfig (bont, újra) | ctx (Close, kilép)
      hiba  → vár: backoff (MinBackoff, duplázva, max MaxBackoff) | reconfig (backoff nullázva) | ctx
```

A `connect(target)` lépései:
1. `goobs.New` (jelszóval, eldobott belső naplóval, időkorláttal).
2. Hibánál a `classifyConnectError` dönt: a WebSocket 4009-es lezárás → `auth_failed`, minden más → `unreachable`.
3. `checkVersion` – legalább obs-websocket 5.3.0 (`MinWebSocketVersion`), különben `unsupported_version`.
4. Elindítja az eseményfigyelő gorutint. Ez a `handleEvent`-et hívja; a kapcsolat végén `setDisconnected`, és lezárja a `done` csatornát.
5. **Előbb** lekéri a teljes állapotot: `refresh` (jelenetek, Stúdió mód), `refreshInputs`, `refreshItems`, `syncOutputs`. **Csak utána** állítja be a `c.conn` mezőt. Így a felület soha nem lát „kapcsolódva, de üres” állapotot.
6. `go c.syncLoop(...)` – aktív kimenetnél `SyncInterval` (10 mp) időközönként szinkronizálja az időtartamot.

A `SetTarget` (új OBS cím vagy jelszó) a `reconfig` csatornán jelez a `Run`-nak, amely azonnal bont és újracsatlakozik.

#### A kapcsolat állapotai

```mermaid
stateDiagram-v2
    state "Nincs mivel csatlakozni<br/>not_configured / password_undecryptable" as NC
    state "Csatlakozás<br/>connecting" as CO
    state "Kapcsolódva<br/>connected = true" as OK
    state "Várakozás újrapróbálás előtt<br/>unreachable / auth_failed / unsupported_version" as WT

    [*] --> NC: nincs OBS cím vagy a jelszó nem fejthető vissza
    [*] --> CO: van érvényes cél
    NC --> CO: SetTarget (Beállítások mentése)
    CO --> OK: hitelesítés, verzió és teljes állapot rendben
    CO --> WT: hiba
    WT --> CO: letelt a várakozás (2, 4, 8 … legfeljebb 30 mp)
    WT --> CO: SetTarget (a várakozás nullázódik)
    OK --> CO: megszakadt (disconnected), azonnali újrapróba
    OK --> CO: SetTarget (bontás, majd újra)
    OK --> [*]: ctx megszűnt (leállítás)
```

- Az állapot okát az `ErrorCode` mondja meg, a felület ezt mutatja a piros sávban. Az ábrán a kódok neve is szerepel.
- A `Run` ciklus a `Kapcsolódva` állapotból kilépve az első próbát azonnal megteszi. Csak a sikertelen próbák után vár, egyre hosszabban.

#### A csatlakozás üzenetváltása

```mermaid
sequenceDiagram
    participant R as Client.Run
    participant C as Client.connect
    participant G as goobs
    participant O as OBS
    R->>C: connect(target)
    C->>G: goobs.New(cím, jelszó, időkorlát)
    G->>O: WebSocket kapcsolat
    O-->>G: Hello (challenge, salt)
    G->>O: Identify (jelszóból és salt-ból, majd a challenge-ből képzett hash)
    alt rossz jelszó
        O-->>G: lezárás 4009-es kóddal
        G-->>C: hiba
        C-->>R: auth_failed
    else rendben
        O-->>G: Identified
        C->>O: GetVersion
        Note over C: obs-websocket legalább 5.3.0, különben unsupported_version
        C->>G: Listen(handleEvent) külön gorutinban
        C->>O: GetStudioModeEnabled, GetSceneList
        C->>O: GetInputList, majd forrásonként GetInputVolume és GetInputMute
        C->>O: GetSceneItemList, csoportonként GetGroupSceneItemList
        C->>O: GetStreamStatus, GetRecordStatus
        Note over C: csak most: c.conn = kapcsolat, notify()
        C-->>R: done csatorna
        loop amíg él a kapcsolat
            O-)G: események
            G-)C: handleEvent
        end
        G-->>C: a Listen visszatér
        Note over C: setDisconnected, close(done)
        C-->>R: done lezárva, újracsatlakozás
    end
```

- **Az eseményfigyelő gorutin még a kezdeti lekérések előtt elindul,** így a közben érkező események sem vesznek el.
- **A `c.conn` mező csak a teljes lekérés után kap értéket;** addig a `State()` „nincs kapcsolat” állapotot ad.

### Állapot és értesítés

- **`State()`** másolatot ad vissza, így a hívó nem fér hozzá a belső szeletekhez.
  - Ha nincs kapcsolat, a listák üresek, és az `Error`/`ErrorCode` mondja meg az okot.
  - Az előnézeti jelenet csak Stúdió módban szerepel.
  - Az `outputCache.duration(now)` a legutóbbi mért időtartamhoz hozzáadja az azóta eltelt időt; szüneteltetett felvételnél nem lép.
  - Az elrejtett jelenetek és források `Hidden: true` jelzőt kapnak; a szűrés a felületen történik.
- **`Subscribe()`** egy 1 elemű pufferelt csatornát ad.
  - A `notify()` nem blokkol: ha már van függő jelzés, nem küld újat.
  - A feliratkozó a jelzés után a `State()`-et olvassa, így a lassú kliens sem tartja fel a többit, és mindig a legfrissebb állapotot kapja.
  - A `Notify()` kívülről is kiváltható; a szerver használja, ha a konfig változik.

### Eseménykezelés: `handleEvent`

Az új OBS eseményeket itt kell kezelni. A minta:
- **Ha az esemény minden adatot tartalmaz**, a gyorsítótárat közvetlenül módosítja. Ilyen pl. a `CurrentProgramSceneChanged`, az `InputMuteStateChanged` és a `SceneItemEnableStateChanged`.
- **Ha nem**, újra lekéri a megfelelő listát:
  - `SceneCreated`/`SceneRemoved` → `Refresh`;
  - `InputCreated` → `refreshInputsFromEvent`, mert csak lekérdezéssel derül ki, hogy van-e hangja;
  - `SceneItemCreated`/`Removed`/`ListReindexed` → `refreshItemsFromEvent`.
- **Ha változhatott a szerkesztett jelenet** (élő vagy előnézeti jelenet, Stúdió mód), a `refreshItemsIfEditedChanged` cseréli az elemlistát.

### Parancsok és hibák

Minden nyilvános parancs (`SelectScene`, `Transition`, `SetOutput`, `SetRecordPause`, `SetInputMute`, `SetInputVolume`, `SetItemEnabled`) a `current()` kapcsolatot használja; ha nincs, `ErrNotConnected`.

- **`SelectScene`** frissen lekéri a jeleneteket és a Stúdió módot. Stúdió módban az előnézetet állítja (`SetCurrentPreviewScene`), egyébként az élő jelenetet.
- **`Transition`** csak Stúdió módban működik, különben `ErrStudioModeOff`.
- **`SetOutput`** előbb szinkronizál; ha a kimenet már a kért állapotban van, nem küld kérést.
- **`SetRecordPause`** nem futó felvételnél `ErrRecordNotActive`.
- **`SetInputVolume`** csak −100…0 dB értéket fogad el (`ErrInvalidVolume`). Az OBS −∞ értékét a `clampDb` −100-ra alakítja, mert JSON-ban nem ábrázolható.
- **`SetItemEnabled`:**
  - csoport eleménél a csoport **nevével** címez (`WithSceneName`), egyébként a jelenet UUID-jával;
  - ismeretlen elemnél előbb egyszer frissít, és csak utána ad `ErrUnknownItem` hibát. Az audio forrásoknál (`checkInput`) ugyanígy működik.
- **Az OBS elutasítása** `RequestError` lesz.
- **A „disconnected” szövegű goobs hibát** a `requestErr` `ErrNotConnected`-re fordítja.

### A jelenetelemek sorrendje

- Az OBS alulról felfelé indexel, a felület felülről lefelé mutat; a `sortedItems` megfordítja.
- A csoportok elemei közvetlenül a csoport után következnek, `Group` mezővel.
- A beágyazott jeleneteket a kód nem bontja ki.
- Az OBS a csoport elemeinek eseményében a csoportot adja meg jelenetként. A `handleItemEnableEvent` ebből ismeri fel, hogy csoportelemről van szó.

---

## 4. `internal/obs/obstest` – hamis OBS

Az obs-websocket v5 protokollt utánzó WebSocket szerver.

- **Hitelesítés:** challenge/salt alapú; rossz jelszónál 4009-es lezárással bont.
- **Kérések és események:** a kérésekre a `respond` válaszol; az ebből fakadó eseményeket az `eventsFor` állítja elő, és **a válasz után** küldi ki, mint a valódi OBS.
- **Tesztsegédek:**
  - jelenetek: `SetScenes`, `SwitchProgramScene`, `RenameScene`, `AddScene`;
  - Stúdió mód és kimenetek: `SetStudioMode`, `StartOutput`, `SetOutputDuration`, `ChangeRecordFile`;
  - audio és elemek: `SetInputs`, `ChangeInputVolume`, `SetSceneItems`, `ItemEnabled`;
  - események és hibák: `Emit`, `Fail`;
  - ellenőrzés: `Requests`, `RequestsOf` (a beérkezett kérések visszanézéséhez);
  - indítás és leállítás: `Stop`, `Start` (újracsatlakozási tesztekhez, ugyanazon a címen).
- **Ismeretlen kérésre** 204-es kóddal válaszol (`UnknownRequestType`).

**Új OBS kérés támogatásakor ezt is bővíteni kell**, különben a kliens a tesztekben hibát kap.

---

## 5. `internal/server` – HTTP réteg

### Felépítés

- **`Server.ServeHTTP`:** minden nem GET/HEAD/OPTIONS kérésnél először a `requireJSONBody` fut, `Content-Type: application/json` nélkül 415 a válasz. Ez a CSRF ellen is véd: egyszerű űrlapról ilyen kérés nem küldhető, és a süti `SameSite=Strict`.
- **Útválasztás:** `http.ServeMux`, Go 1.22+ mintákkal (`"POST /api/scene"`).
- **Védett útvonalak:** a `requireSession` mögött vannak. Érvénytelen munkamenetnél az `/api/` alatti útvonalakra 401 a válasz, az oldalak a `/login`-ra irányítanak. Ha a munkamenet meghosszabbodott, a sütit is megújítja.
- **Konfig:** a `Server` a `mu` alatt tartja az aktuális konfigot (`cfg`) és az induláskorit (`running`).

### Útvonalak

| Útvonal | Kezelő | Megjegyzés |
|---|---|---|
| `GET /login`, `POST /login`, `POST /logout` | `auth.go` | nyilvános |
| `GET /style.css`, `GET /login.js` | fájlszerver | nyilvános (a belépési oldalhoz) |
| `GET /api/state` | `handleState` | a teljes állapot |
| `GET /api/events` | `events.go` | SSE: `event: state`, 20 mp-es keepalive |
| `POST /api/scene` | `handleScene` | `{"sceneUuid"}` |
| `POST /api/transition` | `handleTransition` | `{}` |
| `POST /api/stream`, `POST /api/record` | `outputHandler` | `{"action": "start"\|"stop"}`; felvételnél `"pause"\|"resume"` is |
| `POST /api/input/mute` | `handleInputMute` | `{"inputUuid", "muted"}` |
| `POST /api/input/volume` | `handleInputVolume` | `{"inputUuid", "volumeDb"}` |
| `POST /api/sceneitem` | `handleSceneItem` | `{"sceneUuid", "groupName"?, "sceneItemId", "enabled"}` |
| `GET /api/settings`, `PUT /api/settings` | `settings.go` | a PUT részleges |
| `POST /api/settings/password` | `handlePasswordChange` | `{"currentPassword", "newPassword"}` |
| `GET /beallitasok` | `page("settings.html")` | |
| `GET /` | fájlszerver | `index.html`, `app.js` stb. |

A sikeres parancsok válasza a friss állapot, így a felület akkor is frissül, ha az SSE késik.

### Élő frissítés: az OBS eseménytől a böngészőig

Példa: valaki az OBS-ben élő jelenetet vált, és két böngésző van nyitva.

```mermaid
sequenceDiagram
    participant O as OBS
    participant L as Listen gorutin
    participant C as obs.Client
    participant H1 as SSE kezelő (1. böngésző)
    participant H2 as SSE kezelő (2. böngésző)
    participant K1 as 1. böngésző
    participant K2 as 2. böngésző
    O-)L: CurrentProgramSceneChanged
    L->>C: handleEvent, majd setProgram(uuid)
    Note over C: mu alatt frissül a gyorsítótár
    C->>C: refreshItemsIfEditedChanged
    C-)H1: notify (jelzés a csatornán, nem blokkol)
    C-)H2: notify
    H1->>C: State() + restartRequired
    H1-->>K1: event: state (teljes JSON)
    H2->>C: State() + restartRequired
    H2-->>K2: event: state (teljes JSON)
    K1->>K1: render(state)
    K2->>K2: render(state)
```

- **Minden nyitott böngészőhöz tartozik egy saját SSE kezelő** (`handleEvents`), amely a `Subscribe()` egy elemű csatornáján várja a jelzést.
- **Az összevonás miatt a lassú kliens sem okoz gondot.** Ha több változás gyorsan követi egymást, a jelzések összevonódnak, és a kezelő a következő `State()` hívással már a legfrissebb állapotot küldi. Ezért kell mindig teljes állapotot küldeni, nem változásokat.
- **Parancsnál is ugyanez az út.** Ha a felületről indul a parancs (pl. `POST /api/scene`), a kérő a HTTP válaszban azonnal megkapja az új állapotot, a többi böngésző pedig az OBS eseményén keresztül, a fenti úton.

### Kérés-dekódolás és hibák

- **`decodeJSON`:** 64 KB-os korlát és `DisallowUnknownFields`, így az elgépelt mezőnév 400-at ad. A kötelező mezők mutatók (`*bool`, `*int`), hogy a hiányuk felismerhető legyen.
- **`writeOBSError`** fordítja az `obs` hibáit HTTP kódra:

| Hiba | Kód |
|---|---|
| `ErrNotConnected` | 503 |
| `ErrInvalidAction`, `ErrInvalidVolume` | 400 |
| `ErrUnknownScene`, `ErrUnknownInput`, `ErrUnknownItem` | 404 |
| `ErrStudioModeOff`, `ErrRecordNotActive` | 409 |
| `RequestError` (az OBS elutasította) | 502 |
| egyéb | 500 (naplózva) |

- **Hibaválasz:** mindig `{"error": "<magyar üzenet>"}`.

### Állapot: `apiState`

Az `/api/state` és az SSE a `Server.state()` eredményét küldi. Ez az `obs.State` beágyazva, plusz `restartRequired`: igaz, ha a mentett port vagy tanúsítvány eltér a futótól (`running`).

### Beállítások: `settings.go`

- **`OBSTarget(cfg)`** a konfigból előállítja az OBS célt. Visszafejti a DPAPI jelszót; ha nem sikerül, `PasswordUndecryptable`, és a kliens nem próbálkozik.
- **`GET /api/settings`:** soha nem adja vissza a jelszót, csak az `obsPasswordSet` jelzőt.
- **`PUT /api/settings` (`settingsUpdate`):** minden mező elhagyható, csak a megadottak változnak.
  - OBS cím: `host:port` ellenőrzés (`validateHostPort`); jelszó: üres = marad a régi. Bármelyik változásakor `SetTarget`, vagyis azonnali újracsatlakozás.
  - Port: 1–65535 (`config.ValidPort`).
  - Tanúsítvány: csak betölthető saját tanúsítványt ment (`tlscert.LoadCustom`), különben a következő indítás leállna.
  - Elrejtési listák: a `cleanUUIDs` kiszűri az üres és az ismétlődő elemeket. Nem létező UUID maradhat.
  - Mentés után `obs.SetHidden`, ez értesíti a feliratkozókat, így a `restartRequired` is azonnal frissül.
- **Jelszócsere:**
  - rossz jelenlegi jelszó: 403;
  - 8 karakternél rövidebb új jelszó: 400;
  - siker után a `Sessions.DeleteAllExcept` a cserélő kivételével minden munkamenetet töröl.

---

## 6. Kisebb csomagok

### `internal/config`

- **`Config`:** `Version`, `Port`, `TLS{CertFile, KeyFile}`, `OBS{Address, PasswordDPAPI}`, `UI{PasswordBcrypt, HiddenScenes, HiddenInputs}`.
- **`Load`:**
  - ha nincs fájl, alapértékekkel létrehozza;
  - hibás JSON, ismeretlen verzió vagy érvénytelen port esetén hibát ad, és a fájlhoz nem nyúl.
- **`Save` / `WriteFileAtomic`:** ideiglenes fájlba ír, `Sync`, majd átnevezi, így egy félbeszakadt írás nem rontja el a konfigot.
- **Új konfigmező felvétele:** a `Config`-ba kell tenni, majd szükség szerint a `settingsResponse`/`settingsUpdate`-be. Ha nem visszafelé kompatibilis, a `CurrentVersion` növelése is kell.

### `internal/auth`

- **`password.go`:**
  - bcrypt (költség: 12);
  - `GeneratePassword`: 16 karakter, betűk és számok;
  - `EnsurePassword`: első indításkor generál, és elmenti a hash-t.
- **`session.go`:**
  - a tokenek csak SHA-256 hash-ként vannak a memóriában és a `sessions.json`-ban;
  - 30 napos, csúszó lejárat;
  - a `Touch` legfeljebb óránként ír a fájlba (`persistInterval`);
  - a lejártakat betöltéskor törli.

### `internal/secret`

`Encrypt`/`Decrypt` a `CryptProtectData` függvénnyel. Paraméterei:
- `CRYPTPROTECT_LOCAL_MACHINE`, azaz gépszintű: így a kézi futtatás és a LocalService szolgáltatás is olvassa;
- `UI_FORBIDDEN`;
- saját entrópia;
- base64 kódolás.

Másik gépen a visszafejtés `ErrUndecryptable` hibát ad.

### `internal/tlscert`

- **`Load(dir, tls)`:** ha van saját tanúsítvány, `LoadCustom`, különben `LoadOrCreate`.
- **`LoadOrCreate`:** ECDSA P-256, 10 évig érvényes önaláírt tanúsítvány. Az alternatív nevek (SAN): `localhost`, a gépnév és a gép IP-címei.
- **`Resolve`:** a relatív útvonalat az adatmappához képest értelmezi.

### `internal/applog`

- **`Rotator`:** `io.Writer`. Ha a következő írás túllépné a korlátot, átnevez: `log` → `.1` → `.2` → `.3`, a legrégebbit törli. Alapérték: 5 MB, 3 régi fájl.
- **`AcquireLock`:** `CreateFile` megosztás nélkül (`share = 0`).
  - A második megnyitás `ERROR_SHARING_VIOLATION` hibát kap, ebből lesz az `ErrLocked`; a fájlt nem módosítja.
  - Hozzáférés megtagadásánál `ErrNotWritable`.
  - A zár a folyamat kilépésekor magától feloldódik.
- **`CheckWritable`:** ideiglenes fájllal próbál írni.

### `internal/service`

- **`command.go`:** `Parse` és `Usage`; platformfüggetlen.
- **`service_windows.go`:**
  - **`Install`** újrafuttatható:
    - létrehozza a szolgáltatást, vagy frissíti, ha már létezik;
    - `NT AUTHORITY\LocalService` fiók, `StartAutomatic` + `DelayedAutoStart`;
    - újraindítási műveletek: 5 / 10 / 30 mp, és `SetRecoveryActionsOnNonCrashFailures(true)`, hogy a hibakóddal való kilépés is újraindítást váltson ki;
    - `icacls … /grant *S-1-5-19:(OI)(CI)M` az adatmappára;
    - `netsh advfirewall` szabály: törlés, majd újra felvétel az aktuális portra, `profile=private,domain`.
  - **`Uninstall`:** leállít, töröl, eltávolítja a tűzfalszabályt és a jogot; az adatfájlok maradnak.
  - **`Start` / `Stop`:** legfeljebb 30 mp-ig várnak a kért állapotra.
  - **`Run` és a `handler.Execute`:**
    - a `run(ctx)` külön gorutinban fut;
    - Stop/Shutdown kérésre a ctx megszűnik, és megvárja a szabályos leállást;
    - ha a `run` magától ér véget (pl. indítási hiba), 1-es szolgáltatás-specifikus kóddal lép ki, így a Windows újraindítja.
  - **`Exists`:** csak lekérdezési joggal nyitja meg a szolgáltatáskezelőt; a jog nélküli tesztek használják.

---

## 7. A webfelület: `web/static`

Vanilla HTML/JS/CSS, keretrendszer és build lépés nélkül. A `web/embed.go` `Static()` függvénye adja a `fs.FS`-t.

| Fájl | Tartalom |
|---|---|
| `login.html`, `login.js` | belépés (`POST /login`) |
| `index.html`, `app.js` | vezérlő oldal |
| `settings.html`, `settings.js` | Beállítások oldal |
| `style.css` | közös sötét téma (CSS változók: `--live`, `--ok`, `--panel` stb.) |

### `app.js`

- **Állapot:** egyetlen `state` objektum, mindig a szervertől kapott utolsó állapot. A `render(state)` mindent ebből rajzol újra.
- **Élő frissítés:**
  - `EventSource("/api/events")`;
  - ha végleg lezárult, egy `/api/state` hívással megnézi, hogy 401-e (ekkor a belépési oldalra irányít), egyébként 3 mp múlva újrakapcsolódik.
- **Időtartam:** a `durationMs`-t a beérkezés pillanatához (`performance.now()`) viszonyítva számolja tovább, így másodpercenként léptethető, szerverkérés nélkül.
- **Felület:**
  - stream és felvétel kártyák: leállítás előtt `confirm()`, szünet/folytatás megerősítés nélkül;
  - jelenetgombok: élő és előnézeti jelölés; az elrejtett jelenetek kimaradnak;
  - elemek: kapcsolók. Hibánál visszaállnak a valós állapotra.
- **Audio:**
  - a sorok elemeit UUID szerint újrahasznosítja, hogy a húzott csúszka ne vesszen el;
  - húzás közben a beérkező állapot nem írja felül a csúszkát (`dragging`);
  - legfeljebb 10 kérés megy másodpercenként, elengedéskor a végső érték.
- **Ha nincs OBS cím** (`errorCode === "not_configured"`), a Beállítások oldalra irányít.

### `settings.js`

- Négy önálló űrlap: OBS kapcsolat, elrejtés, jelszó, port és tanúsítvány. Mindegyik csak a saját mezőit küldi a részleges `PUT /api/settings`-nek. A közös `submitForm` kezeli a gombtiltást és a hibaüzenetet.
- Az elrejtési listát az élő állapot jeleneteiből és forrásaiból építi. A már nem létező, de mentett UUID-kat is mutatja, hogy mentéskor ne vesszenek el. A felhasználó jelöléseit a beérkező frissítések nem írják felül (`hiddenDirty`).

---

## 8. Tesztek

```
go test ./...                              # minden
go test ./internal/server -run TestInput   # egy csoport
go test -race ./internal/obs ./internal/server
```

| Hely | Mit ellenőriz |
|---|---|
| `internal/obs/conn_test.go` | újracsatlakozás, értesítés bontáskor, leállítás |
| `internal/server/*_test.go` | a teljes HTTP réteg a hamis OBS-szel: jelenetek, Stúdió mód, kimenetek, felvétel, audio, elemek, SSE, beállítások, elrejtés, jelszócsere, port |
| `internal/auth`, `config`, `secret`, `tlscert`, `applog`, `service` | egységtesztek |
| `startup_test.go` | lefordítja az exe-t (`TestMain`), és ideiglenes mappákban futtatja: nem írható mappa (`icacls` tiltással), második példány, hibás konfig, hiányzó saját tanúsítvány, token a naplóban, ismeretlen parancs, jog nélküli `install` |

### A dokumentáció képernyőképei

```
go test -tags screenshots ./tools/screenshots -v
```

A `tools/screenshots` csomag a felület változása után egy paranccsal újra elkészíti a `docs/images` képeit. A szokásos `go test ./...` nem futtatja, mert a `screenshots` build taget igényli.

Működése:
1. **A program felépítése.** A hamis OBS-t élethű példaadatokkal tölti fel (jelenetek, csoportok, audio források, futó stream és felvétel). Erre ugyanazzal a kóddal építi fel a bridge-et, mint a `main.go`.
2. **A böngésző indítása.** Fej nélküli (ablak nélküli) Microsoft Edge-et indít, és a Chrome DevTools protokollon vezérli. Ehhez a meglévő `gorilla/websocket` függőséget használja, új függőség nem kell.
3. **A képek.** Beállítja a munkamenet-sütit, telefonos (390 px, 2× felbontás) és asztali (1280 px) nézetben megnyitja az oldalakat, megvárja a tartalmat, és teljes oldalas képet ment.
4. **A szemléltető cím.** A hamis OBS véletlen helyi címét a képeken a `192.168.1.10:4455` szemléltető címre cseréli; ez csak a megjelenítést érinti.

Új kép felvételéhez a `screenshots_test.go`-ba kell egy újabb navigálás + `waitFor` + `shot` lépés, és a README-kbe a hivatkozás.

Fontos tesztsegédek (`internal/server`):
- `setupLive(t, configure...)` – hamis OBS, futó kliens rövid backoff-fal és bejelentkezett tesztszerver;
- `waitState` / `openEvents().waitFor` – várakozás egy állapotra, `/api/state`-ből vagy SSE-ből;
- `postJSON`, `putSettings`, `getState`, `login`.

A tesztek nem rendszergazdaként futnak; a valódi szolgáltatás-telepítést és a valódi OBS-t kézzel kell kipróbálni (lásd a `tickets.md` T14 kézi listáját).

---

## 9. Bővítési receptek

### Új OBS funkció (pl. egy új vezérlő)

1. **`internal/obs`:**
   - új mező a `Client`-ben és a `State`-ben;
   - lekérés a `connect`-ben, a `c.conn` beállítása előtt;
   - eseménykezelés a `handleEvent`-ben;
   - nyilvános parancsmetódus, amely hiba esetén `requestErr`-t ad vissza;
   - ha kell, új hibaváltozó.
2. **`internal/obs/obstest`:** a kérés és az esemény utánzása, tesztsegéd.
3. **`internal/server`:**
   - útvonal a `New`-ban, a `requireSession` mögött;
   - kezelő `decodeJSON`-nal, a válasz `s.state()`;
   - az új hiba felvétele a `writeOBSError`-ba.
4. **`web/static`:** HTML szakasz, `render`-ből hívott rajzoló függvény, `fetch` POST JSON-nal.
5. **Tesztek:** `internal/server/<funkcio>_test.go` a `setupLive`-val.
6. **Dokumentáció:** a `CLAUDE.md` Állapot része, és új döntés esetén a `docs/dontesek.md`.

### Új beállítás

`config.Config` → `settingsResponse` és `settingsUpdate` (mutató típusú mező) → ellenőrzés a `handlePutSettings`-ben → új űrlap vagy mező a `settings.html`/`settings.js`-ben. Ha csak újraindítással lép életbe, a `restartRequiredLocked` feltételét is bővíteni kell.

---

## 10. Konvenciók

- **Nyelv:** kommentek, hibaüzenetek, naplóüzenetek és felületi szövegek magyarul. Az azonosítók angolul, a Go szokásai szerint.
- **Napló:** `log/slog`, magyar kulcsokkal (`"hiba"`, `"cím"`). Jelszó, token vagy hash nem kerülhet bele, kivéve az első generált jelszót.
- **Azonosítás:** jelenetek és audio források UUID szerint, soha nem név szerint. Kivétel: a csoport elemei, mert az OBS a csoportot a nevével címzi.
- **Formázás:** `gofmt`. A webes fájlok LF sorvéggel.
- **Függőségek:** a `go.mod` `go 1.23.3` sorát nem szabad megemelni. A `go get … @latest` megemelheti, ezért a függőségek verziói rögzítve vannak.
