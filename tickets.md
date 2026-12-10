# Ticketek: OBS Bridge

A `spec.md` alapján. A repóban még nincs kód; az „Érintett kódterületek” a tervezett szerkezetet követik:

| Útvonal | Tartalom |
|---|---|
| `main.go` | belépési pont, parancsok |
| `internal/config` | konfig betöltése és mentése |
| `internal/obs` | OBS kapcsolat és állapot |
| `internal/obs/obstest` | hamis obs-websocket v5 szerver a tesztekhez |
| `internal/server` | HTTP API, SSE, munkamenetek |
| `internal/secret` | DPAPI titkosítás |
| `internal/tlscert` | tanúsítványkezelés |
| `internal/service` | Windows szolgáltatás |
| `web/static` | a felület fájljai |

Minden ticket önálló munkamenetben elvégezhető. Kiindulás: a `spec.md`, ez a fájl és az addig elkészült kód. A felület minden ticketben magyar nyelvű, és a sötét témát követi (K9.1).

**Közös „Elkészült, ha” feltételek** (minden ticketnél kötelező, a ticketek csak az ezen felülieket sorolják fel):

```sh
gofmt -l .          # üres kimenet
go vet ./...
go test ./...
go build -o obs_bridge.exe .
```

---

## T1. Jelenetváltás az elejétől a végéig

**Cél:** az `obs_bridge.exe` elindul, HTTPS-en kiszolgál egy oldalt, amelyen a (hamis vagy valódi) OBS jelenetei gombként látszanak. Egy gomb megnyomása átváltja az élő jelenetet az OBS-ben.

**Blocked by:** nincs

**Scope**
- Go modul (`go.mod`), a függőségek: `goobs`.
- Konzolos indítás (K1.2), az adatmappa az exe mappája.
- `config.json` létrehozása alapértékekkel, ha nem létezik (K2.1, K2.3): `version`, `port` (8443), `obs.address`.
- Az OBS címét ebben a ticketben kézzel kell beírni a fájlba. Atomikus írás (K2.5).
- Önaláírt tanúsítvány generálása és újrahasználata (K4.1, K4.3).
- OBS kapcsolat jelszó nélkül; csatlakozáskor a jelenetlista és az élő jelenet lekérése (K5.1, K5.7 – csak a jelenetekre).
- Az `obstest` hamis szerver: Hello/Identify, `GetVersion`, `GetSceneList`, `SetCurrentProgramScene`.
- `GET /api/state` (csak `connected`, a jelenetek és az élő jelenet).
- `POST /api/scene`: 200, ismeretlen UUID esetén 404, hibás törzsnél 400, ha az OBS elutasítja, 502 (K7 általános szabályok, K7.1 Stúdió mód nélkül).
- Minimális vezérlő oldal (`embed.FS`): jelenetgombok, az élő jelenet kiemelve (K9.3), betöltéskor és kattintás után frissül.

**Out of scope**
- Belépés: ebben a ticketben a felület védelem nélküli, ezért éles használatra még nem alkalmas.
- SSE és újracsatlakozás.
- OBS jelszó.
- Stúdió mód.
- Naplófájl.

**Érintett kódterületek:** `go.mod`, `main.go`, `internal/config`, `internal/tlscert`, `internal/obs`, `internal/obs/obstest`, `internal/server`, `web/static`

**Tesztek**
- Üres adatmappánál létrejön a `config.json` (`version: 1`, `port: 8443`), a `cert.pem` és a `key.pem`; második indításkor ugyanaz a tanúsítvány töltődik be.
- Ha a hamis OBS-ben két jelenet van, a `GET /api/state` mindkettőt visszaadja, sorrendben, a megfelelő élő jelenet UUID-val.
- A `POST /api/scene` érvényes UUID-ra a hamis szerver `SetCurrentProgramScene` kérést kap, és 200 a válasz.
- Ismeretlen UUID-ra 404, hibás JSON-ra 400, és ha a hamis szerver hibát ad vissza, 502.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test ./internal/server -run TestScene` sikeres;
- kézi próba: `obs_bridge.exe` + valódi OBS 30 → `https://localhost:8443` oldalon a jelenetváltás működik.

---

## T2. Belépés és munkamenetek

**Cél:** a felület csak a generált jelszóval érhető el, és a bejelentkezés 30 napig, újraindítás után is megmarad.

**Blocked by:** T1

**Scope**
- Generált felületi jelszó, ha nincs a konfigban: bcrypt hash a konfigba, a jelszó egyszer a konzolra kerül (K3.2).
- `GET /login` oldal; `POST /login`, `POST /logout` (K3.5, K3.6).
- Munkamenet-cookie a K3.3 szerinti attribútumokkal; `sessions.json`, benne csak SHA-256 hash-ek.
- A munkamenet 30 napig él az utolsó használattól, a lejártak induláskor törlődnek (K3.4).
- Védelem minden oldalon és API-n: munkamenet nélkül az oldalak átirányítanak, az API 401-et ad (K3.1).
- Az állapotot módosító kérések `Content-Type: application/json` nélkül elutasítva (K3.8).
- A vezérlő oldalon „Kijelentkezés” gomb.

**Out of scope**
- Jelszócsere (T11).
- A jelszó naplófájlba írása (T13 hozza létre a naplófájlt; addig csak konzolra kerül).

**Érintett kódterületek:** `internal/server` (munkamenet, middleware), `internal/config`, `web/static` (belépési oldal)

**Tesztek**
- Munkamenet nélkül `GET /api/state` → 401; `GET /` → átirányítás a `/login`-ra.
- Helyes jelszóval a cookie `Secure`, `HttpOnly`, `SameSite=Strict`, és vele a `GET /api/state` 200.
- Rossz jelszóval nincs cookie, és általános a hibaüzenet.
- A `sessions.json` nem tartalmazza a nyers tokent.
- A bridge újraindítása (új szerverpéldány ugyanazzal az adatmappával) után a cookie érvényes.
- Szimulált órával 30 nap inaktivitás után 401.
- Kijelentkezés után 401; ismételt kijelentkezés is 200.
- `Content-Type` nélküli `POST /api/scene` elutasítva.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test ./internal/server -run 'TestLogin|TestSession'` sikeres.

---

## T3. Élő frissítés és újracsatlakozás

**Cél:** ha az OBS-ben jelenetet váltanak, vagy az OBS leáll és újraindul, minden nyitott felület 1 másodpercen belül a valós állapotot mutatja.

**Blocked by:** T2

**Scope**
- `GET /api/events` SSE: minden változáskor a teljes állapot, 20 másodpercenként keepalive (K6.2).
- Az OBS jeleneteseményeinek kezelése: élő jelenet változása, a jelenetlista változása, jelenet létrehozása, törlése és átnevezése.
- Újracsatlakozás 2 másodperctől kétszereződő, legfeljebb 30 másodperces szünetekkel (K5.2).
- Kapcsolat nélkül `connected:false` és hibaok; a vezérlő API-k 503-at adnak (K6.5).
- A felületen piros sáv, letiltott vezérlők; az SSE automatikusan újracsatlakozik, 401-re a `/login`-ra irányít (K6.6).
- Az `obstest` kiegészítése: események küldése, a kapcsolat bontása és újraindítása.

**Out of scope**
- Más OBS események (a későbbi ticketek veszik fel a sajátjaikat).

**Érintett kódterületek:** `internal/obs`, `internal/obs/obstest`, `internal/server` (SSE hub), `web/static`

**Tesztek**
- A hamis szerver élőjelenet-váltás eseménye után 1 másodpercen belül SSE üzenet érkezik az új élő jelenettel.
- Új jelenet létrehozása, illetve átnevezése után az állapot ezt tükrözi.
- A hamis szerver leállítása után az állapot `connected:false`, a `POST /api/scene` 503.
- A hamis szerver újraindítása után 30 másodpercen belül (a tesztben rövidített backoff-fal) újra `connected:true` lesz.
- SSE munkamenet nélkül → 401.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test ./internal/obs ./internal/server -run 'TestEvents|TestReconnect'` sikeres;
- kézi próba: két böngészőablakban a jelenetváltás mindkettőben megjelenik, az OBS bezárásakor megjelenik a piros sáv, újranyitáskor eltűnik.

---

## T4. OBS kapcsolat beállítása a felületen

**Cél:** a Beállítások oldalon megadható az OBS címe és jelszava, a bridge azonnal az új adatokkal csatlakozik, és érthetően jelzi, ha valami nem stimmel.

**Blocked by:** T3

**Scope**
- `internal/secret`: gépszintű DPAPI titkosítás és visszafejtés (K2.2).
- OBS jelszavas hitelesítés.
- Beállítások oldal és API:
  - `GET /api/settings` (az OBS jelszót nem adja vissza, csak hogy be van-e állítva);
  - `PUT /api/settings` az OBS címmel és jelszóval;
  - a cím validálása; üres jelszómező nem módosít (K8.1, K8.2 – csak az OBS mezők).
- Mentés után azonnali újracsatlakozás (K5.6).
- Hibaokok a felületen:
  - nincs beállított cím → irányítás a Beállításokra (K5.5);
  - hibás OBS jelszó (K5.4);
  - túl régi OBS (K5.3);
  - nem visszafejthető tárolt jelszó (K2.4).
- „Beállítások” hivatkozás a vezérlő oldalon.

**Out of scope**
- Port és tanúsítvány (T12).
- Elrejtés (T10).
- Jelszócsere (T11).

**Érintett kódterületek:** `internal/secret`, `internal/config`, `internal/obs`, `internal/obs/obstest` (jelszavas hitelesítés, verzió beállítása), `internal/server`, `web/static` (beállítások oldal)

**Tesztek**
- A DPAPI-val titkosított jelszó mentés után visszafejthető; sérült vagy idegen blob esetén a hibaok „jelszó újra megadandó”, és nincs csatlakozási kísérlet.
- `GET /api/settings` nem tartalmazza az OBS jelszót.
- Üres jelszómezővel küldött `PUT` után a tárolt jelszó változatlan.
- Hibás cím (`abc`) → 400.
- Mentés után a bridge a második hamis szerverhez csatlakozik.
- Rossz OBS jelszónál „Hibás OBS jelszó” hibaok.
- 5.2-es obs-websocket verziónál „Nem támogatott OBS verzió”.
- Üres címnél nincs csatlakozási kísérlet, a hibaok „nincs beállítva”.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test ./internal/secret ./internal/server -run 'TestSecret|TestSettings'` sikeres;
- kézi próba: jelszóval védett valódi OBS-hez a felületről be lehet állítani a kapcsolatot.

---

## T5. Stream és felvétel indítása, leállítása, időtartammal

**Cél:** a felületről a stream és a felvétel indítható és leállítható; leállítás előtt megerősítést kér, és mindkettőnél látszik, mióta megy.

**Blocked by:** T3

**Scope**
- `POST /api/stream`, `POST /api/record` `start`/`stop` művelettel; ha már a kért állapotban van, 200 (K7.3, K7.4).
- A stream és a felvétel állapota és időtartama az állapotban; a stream és a felvétel állapotváltozási eseményeinek kezelése.
- Aktív kimenetnél 10 másodpercenként szinkronizálás az OBS-szel (K6.4).
- A felületen gombok állapotjelzéssel; megerősítés csak leállításkor (K7.5); az időtartam helyben lép.

**Out of scope**
- Szüneteltetés és fájlnév (T6).

**Érintett kódterületek:** `internal/obs`, `internal/obs/obstest`, `internal/server`, `web/static`

**Tesztek**
- `{"action":"start"}` → a hamis szerver `StartStream` kérést kap.
- Az OBS stream-indítási eseménye után az állapotban `active:true`.
- `stop` nem futó streamnél 200, és nem küld hibát okozó kérést.
- Ismeretlen `action` → 400.
- A felvételre ugyanez.
- Az időtartam a szinkronizálás után megegyezik a hamis szerver által adott értékkel.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test ./internal/server -run 'TestStream|TestRecord'` sikeres;
- kézi próba: valódi OBS-ben a felvétel indul és leáll, leállításkor megjelenik a megerősítés.

---

## T6. Felvétel szüneteltetése és a fájlnév kijelzése

**Cél:** a felvétel szüneteltethető és folytatható, és a felületen látszik a rögzített fájl neve, mappa nélkül.

**Blocked by:** T5

**Scope**
- `pause`/`resume` művelet; nem aktív felvételnél 409 (K7.4).
- Szüneteltetett állapotban az időtartam nem lép.
- Fájlnév (K7.6):
  - indításkor és fájlváltáskor a legújabb, leállításkor az utoljára mentett;
  - a következő felvétel indításáig megmarad;
  - ha az OBS nem adja meg, „—”.

**Out of scope:** visszajátszási puffer, virtuális kamera.

**Érintett kódterületek:** `internal/obs`, `internal/obs/obstest`, `internal/server`, `web/static`

**Tesztek**
- `pause` aktív felvételnél → `PauseRecord`, az állapotban `paused:true`.
- `pause` nem aktív felvételnél → 409.
- Ha a felvétel `C:\rec\2026-12-10 10-00-00.mkv` elérési úttal indul, az állapotban `2026-12-10 10-00-00.mkv` szerepel.
- Fájlváltás után az új név jelenik meg.
- Leállítás után a név megmarad; új indításkor elérési út nélkül „—”.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test ./internal/server -run TestRecord` sikeres.

---

## T7. Stúdió mód: előnézet és átmenet

**Cél:** ha az OBS Stúdió módban van, a jelenetgomb az előnézetet állítja, és egy „Átmenet” gomb küldi élőbe.

**Blocked by:** T3

**Scope**
- `studioMode` és az előnézeti jelenet az állapotban; a Stúdió mód és az előnézeti jelenet változási eseményeinek kezelése.
- `POST /api/scene` Stúdió módban az előnézeti jelenetet állítja (K7.1).
- `POST /api/transition`; Stúdió mód nélkül 409 (K7.2).
- A felületen az előnézeti jelenet külön kiemelése (K9.3); az „Átmenet” gomb csak Stúdió módban látszik.

**Out of scope:** a Stúdió mód kapcsolása, átmenet választása.

**Érintett kódterületek:** `internal/obs`, `internal/obs/obstest`, `internal/server`, `web/static`

**Tesztek**
- Stúdió módban a `POST /api/scene` → `SetCurrentPreviewScene`; nélküle `SetCurrentProgramScene`.
- `POST /api/transition` Stúdió módban → `TriggerStudioModeTransition`; nélküle 409.
- A Stúdió mód bekapcsolásáról szóló esemény után az SSE állapotban `studioMode:true` és az előnézeti UUID szerepel.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test ./internal/server -run TestStudio` sikeres.

---

## T8. Audio: némítás és hangerő

**Cél:** minden audio forrás megjelenik a felületen, némítható, és a hangereje dB-ben állítható; az OBS-ben végzett módosítás is azonnal látszik.

**Blocked by:** T3

**Scope**
- Audio források felderítése: azok az inputok, amelyeknek van hangereje, a globálisakkal együtt.
- Állapot: UUID, név, némítás, dB.
- Az inputok létrehozási, törlési, átnevezési, némítási és hangerő-eseményeinek kezelése.
- `POST /api/input/mute`, `POST /api/input/volume`; a −100…0 tartományon kívül 400 (K7.7, K7.8).
- A felületen némításgomb és −60…0 dB-es csúszka: a legalsó állás −100 dB („−∞”), húzás közben legfeljebb 10 kérés másodpercenként, elengedéskor a végső érték.

**Out of scope:** elrejtés (T10), VU méter.

**Érintett kódterületek:** `internal/obs`, `internal/obs/obstest`, `internal/server`, `web/static`

**Tesztek**
- A hamis szerver két audio és egy hang nélküli inputja közül csak a két audio jelenik meg az állapotban.
- `{"muted":true}` → `SetInputMute`; ismételt kérés is 200.
- `volumeDb: -12.5` → `SetInputVolume` a megfelelő értékkel.
- `volumeDb: 5` → 400.
- Ismeretlen `inputUuid` → 404.
- A hangerő változásáról szóló esemény után az SSE állapot frissül.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test ./internal/server -run TestInput` sikeres.

---

## T9. Jelenetelemek láthatósága, csoportokkal

**Cél:** a szerkesztett jelenet elemei (a csoportok tartalmával együtt) a felületen ki-be kapcsolhatók, és a lista a szerkesztett jelenet változásakor frissül.

**Blocked by:** T7 (a szerkesztett jelenet Stúdió módtól függ)

**Scope**
- A szerkesztett jelenet elemei: a legfelső szint és a csoportok elemei, csoporttagsággal; beágyazott jeleneteket nem bont ki (K7.9).
- Az elemek láthatósági, létrehozási, törlési és sorrendváltozási eseményeinek kezelése; frissítés a szerkesztett jelenet változásakor.
- `POST /api/sceneitem` (csoportelemnél `groupName`-mel).
- A felületen kapcsolók, a csoportok elemei behúzva.

**Out of scope:** más jelenetek elemei, elemek átrendezése.

**Érintett kódterületek:** `internal/obs`, `internal/obs/obstest`, `internal/server`, `web/static`

**Tesztek**
- Ha a jelenetben egy forrás és egy két elemet tartalmazó csoport van, az állapotban 4 elem szerepel (a forrás, a csoport és annak két eleme), a csoporttagsággal.
- Egy beágyazott jelenet elemei nem jelennek meg.
- `enabled:false` → `SetSceneItemEnabled`; csoportelemnél a csoport nevével.
- Ismeretlen `sceneItemId` → 404.
- Stúdió módban az előnézeti jelenet váltásakor az elemlista az új jelenetére cserélődik.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test ./internal/server -run TestSceneItem` sikeres.

---

## T10. Jelenetek és audio források elrejtése

**Cél:** a Beállítások oldalon jelenetek és audio források elrejthetők; ezek eltűnnek a vezérlő oldalról, és az átnevezés sem szünteti meg az elrejtést.

**Blocked by:** T4, T8

**Scope**
- Elrejtési listák a konfigban, UUID szerint (K2.2).
- A Beállítások oldalon jelölőnégyzetek az összes jelenethez és audio forráshoz (K8.4).
- `hidden` jelző az állapotban; a vezérlő oldal kihagyja az elrejtetteket.
- Ha az élő jelenet el van rejtve, a neve az állapotsávban akkor is látszik (K7.10).

**Out of scope:** elemek elrejtése.

**Érintett kódterületek:** `internal/config`, `internal/server`, `web/static`

**Tesztek**
- Elrejtett jelenet UUID-jára az állapotban `hidden:true` szerepel, és ez újraindítás után is megmarad.
- A hamis OBS-ben átnevezett jelenet továbbra is `hidden:true`.
- Nem létező UUID a listában nem okoz hibát.
- Elrejtett audio forrásra ugyanez.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test ./internal/server -run TestHidden` sikeres.

---

## T11. Felületi jelszó cseréje

**Cél:** a Beállítások oldalon a felületi jelszó megváltoztatható; utána minden más eszköz kijelentkezik.

**Blocked by:** T2, T4

**Scope**
- `POST /api/settings/password`:
  - a jelenlegi jelszó kötelező;
  - az új jelszó legalább 8 karakter;
  - siker után a többi munkamenet érvénytelen, a cserélőé megmarad (K3.7, K8.3).
- Űrlap a Beállítások oldalon.

**Out of scope:** elfelejtett jelszó visszaállítása (nyitott kérdés a `spec.md`-ben).

**Érintett kódterületek:** `internal/server`, `internal/config`, `web/static`

**Tesztek**
- Rossz jelenlegi jelszóval a válasz 400 vagy 403, és a jelszó nem változik.
- 7 karakteres új jelszó → 400.
- Sikeres csere után a második munkamenet 401-et kap, a cserélő 200-at.
- A régi jelszóval a belépés sikertelen, az újjal sikeres.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test ./internal/server -run TestPasswordChange` sikeres.

---

## T12. Port és saját tanúsítvány beállítása

**Cél:** a Beállítások oldalon módosítható a port, és megadható saját tanúsítvány; mentés után a felület jelzi, hogy újraindítás szükséges, és az újraindítás után az új beállítás érvényes.

**Blocked by:** T4

**Scope**
- `PUT /api/settings`: port (1–65535), tanúsítvány és kulcs útvonala.
- `restartRequired` az állapotban, amíg a futó és a mentett érték eltér (K4.4).
- Saját tanúsítvány betöltése indításkor; ha nem tölthető be, hibaüzenettel leáll (K4.2).
- Port módosításakor figyelmeztetés a tűzfalszabályról (K8.5).

**Out of scope:** újraindítás gomb (nyitott kérdés), a tűzfalszabály módosítása.

**Érintett kódterületek:** `internal/config`, `internal/tlscert`, `internal/server`, `web/static`

**Tesztek**
- Port 0 vagy 70000 → 400.
- Érvényes port mentése után `restartRequired:true`; ugyanarra az értékre visszaírva `false`.
- Megadott érvényes saját cert/key esetén indításkor ez a tanúsítvány jelenik meg (a tanúsítvány ujjlenyomatával ellenőrizve).
- Nem létező cert fájlnál az indítás hibával leáll.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test ./internal/tlscert ./internal/server -run 'TestTLS|TestPort'` sikeres.

---

## T13. Üzembiztos indítás és naplófájl

**Cél:** a bridge felügyelet nélkül is biztonságosan indul. Nem írható mappánál, futó másik példánynál vagy hibás konfignál érthető üzenettel leáll, és minden eseményt forgatott naplófájlba ír.

**Blocked by:** T2

**Scope**
- Az adatmappa írhatóságának ellenőrzése, leállás javaslattal (K1.6).
- Zároló fájl (`obs_bridge.lock`), a második példány leáll, és semmit nem módosít (K1.7).
- Hibás `config.json` → leállás, a fájl változatlan (K2.3).
- `obs_bridge.log` forgatással (kb. 5 MB, 3 régi példány); jelszó és token nem kerülhet bele, kivéve a generált első jelszót (K1.8, K3.2).
- Nem nulla kilépési kód minden indítási hibánál.

**Out of scope:** Windows szolgáltatás (T14).

**Érintett kódterületek:** `main.go`, `internal/config`, új `internal/applog`

**Tesztek** (a lefordított exe futtatása ideiglenes mappában, `os/exec`-kel)
- Írásvédett mappában nem nulla kilépési kód, és a kimenetben szerepel a mappa neve.
- A második példány nem nulla kóddal lép ki, és a `config.json` módosítási ideje nem változik.
- Hibás JSON esetén leáll, és a fájl tartalma bájtra azonos.
- A napló kis méretkorláttal forog, és legfeljebb 3 régi fájl marad.
- Belépés után a naplóban nem szerepel a munkamenet-token.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test . -run TestStartup` sikeres.

---

## T14. Windows szolgáltatás

**Cél:** az `obs_bridge install` után a bridge a Windows indulásakor magától fut LocalService fiókkal, és a hálóról elérhető; az `uninstall` mindent visszaállít, az adatok kivételével.

**Blocked by:** T13

**Scope**
- `install`, `uninstall`, `start`, `stop`; rendszergazdai jog nélkül érthető hiba és nem nulla kilépési kód (K1.3).
- `install`:
  - LocalService fiók, késleltetett automatikus indítás, újraindítás leállás után;
  - írási jog az adatmappára;
  - tűzfalszabály a konfigban szereplő portra, Privát és Tartományi profillal (K1.4).
- `uninstall`: a szolgáltatás és a tűzfalszabály törlése, az adatmappa érintetlen (K1.5).
- Szolgáltatásként a napló csak fájlba kerül; leállításkor a kapcsolatok szabályosan lezárulnak.

**Out of scope:** telepítőcsomag, automatikus frissítés.

**Érintett kódterületek:** `main.go`, `internal/service`

**Tesztek**
- Automatizált: a parancsfeldolgozás (ismeretlen parancs → használati útmutató, nem nulla kód); rendszergazdai jog nélkül az `install` nem nulla kóddal lép ki, és nem regisztrál szolgáltatást.
- Kézi, rendszergazdaként:
  - `install` után az `sc qc obs_bridge` LocalService fiókot és késleltetett automatikus indítást mutat;
  - a tűzfalszabály létezik;
  - `start` után a felület elérhető egy másik gépről;
  - `uninstall` után a szolgáltatás és a szabály eltűnik, a `config.json` megmarad.

**Elkészült, ha:**
- teljesülnek a közös feltételek;
- `go test ./internal/service` sikeres;
- a kézi ellenőrzési lista minden pontja teljesül.
