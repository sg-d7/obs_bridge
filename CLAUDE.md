# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Nyelv

A felhasználóval magyarul kommunikálj. A dokumentáció, a webes felület szövegei és a kódkommentek is magyarul készülnek.

## Állapot

A követelmények a `spec.md`-ben, a feladatok a `tickets.md`-ben vannak (T1–T14). **Elkészült: T1–T14** (mind); a T14 kézi, rendszergazdai ellenőrzési listája még hátravan. Az alább leírt architektúra a teljes célállapot; ami még nincs kész, az a hozzá tartozó ticketben szerepel.

A jelenlegi állapot: a belépés és a munkamenetek működnek (`internal/auth`, `internal/server/auth.go`); a jelszócsere (`POST /api/settings/password`) a cserélő kivételével minden munkamenetet töröl. Az élő frissítés (`/api/events`, SSE) és az OBS újracsatlakozás (`obs.Client.Run`) működik; az állapot OBS eseményekből frissül, az új OBS eseményeket az `internal/obs/conn.go` `handleEvent` függvényében kell kezelni. Az OBS címe és jelszava a felület Beállítások oldalán (`/beallitasok`, `PUT /api/settings`) állítható; mentéskor az `obs.Client.SetTarget` azonnal újracsatlakoztat. A kapcsolat hiányának okát az állapot `errorCode` mezője adja meg (`internal/obs/client.go`). A DPAPI titkosítás (`internal/secret`) csak Windowson fordul. A stream és a felvétel (`internal/obs/outputs.go`) célállapotot kér (`start`/`stop`): ha a kimenet már a kért állapotban van, nem küld kérést; az időtartamot a kliens aktív kimenetnél `SyncInterval` időközönként szinkronizálja, a `State` pedig a mérés óta eltelt időt hozzáadja. A felvétel szüneteltethető (`pause`/`resume`, nem futó felvételnél 409); szüneteltetve az időtartam nem lép. A fájlnevet (mappa nélkül) a `RecordStateChanged` és `RecordFileChanged` események adják. A jelenetváltás (`obs.Client.SelectScene`) Stúdió módban az előnézeti, egyébként az élő jelenetet állítja; döntés előtt frissen lekéri a Stúdió mód állapotát. Az átmenet (`POST /api/transition`) Stúdió mód nélkül 409. Az audio források (`internal/obs/inputs.go`) azok az inputok, amelyekre a `GetInputVolume` nem ad hibát; a hangerő dB-ben −100…0, a −∞-t az állapot −100-ként adja vissza. A jelenetelemek (`internal/obs/items.go`) mindig a szerkesztett jelenetéi (`itemsSceneUuid`); a csoport elemei a csoport után következnek a `group` mezővel, és a `SetSceneItemEnabled` a csoport nevével címzi őket.

A `PUT /api/settings` részleges: csak a megadott mezők változnak (OBS cím/jelszó, port, saját tanúsítvány, elrejtési listák); OBS újracsatlakozás csak az OBS mezők változásakor történik, a saját tanúsítványt mentés előtt betöltéssel ellenőrzi. Az elrejtést az `obs.Client.SetHidden` jelöli az állapotban (`hidden`), a szűrés a felületen történik. Az `/api/state` és az SSE a szerver `apiState` típusát küldi: az OBS állapota plusz `restartRequired` (a mentett port/tanúsítvány eltér a futótól). Indításkor a sorrend: zároló fájl (`internal/applog`, kizárólagos megnyitás) → írhatóság-ellenőrzés → naplófájl (forgatott, konzolra is) → konfig → tanúsítvány; a második példány így semmilyen fájlt nem módosít. Az indítási tesztek (`startup_test.go`) lefordítják és ideiglenes mappában futtatják az exe-t; a nem írható mappát `icacls` tiltással állítják elő. A parancsfeldolgozás és a szolgáltatás az `internal/service` csomagban van: a `main.mainCode` argumentum nélkül konzolos módban, a szolgáltatáskezelő indításakor (`service.IsService`) szolgáltatásként futtatja a `run(ctx, console)` függvényt; szolgáltatásként a napló csak fájlba megy, és indítási hibánál hibakóddal áll le, hogy a Windows újraindítsa. Az `install` újrafuttatható (frissíti a szolgáltatást és a tűzfalszabályt). A tesztek nem rendszergazdaként futnak; a valódi telepítést csak kézzel lehet ellenőrizni.

Az OBS réteg tesztjei az `internal/obs/obstest` hamis obs-websocket szerverét használják; új OBS kérés támogatásakor ezt is bővíteni kell.

A tervezési döntések és a rögzített fogalmak (munkamenet, élő/előnézeti/szerkesztett jelenet) a `docs/dontesek.md` fájlban vannak, D1–D37 számozással. Új döntést ott kell felvenni. Ha egy döntéstől eltérnél, előbb egyeztesd a felhasználóval.

## Cél

Windowsos Go program, amely a helyi hálón egy **másik gépen futó, egyetlen OBS 30+** példányhoz kapcsolódik az obs-websocket v5 protokollon. Egy beágyazott, jelszóval védett, HTTPS-es webfelületet szolgál ki 1–3 egyidejű felhasználónak, közös jelszóval.

Funkciók:
- jelenetváltás (követi az OBS Stúdió módját);
- stream és felvétel indítása/leállítása (leállításkor megerősítéssel), felvétel szüneteltetése;
- időtartam és a rögzített fájl nevének kijelzése;
- audio némítás és hangerő dB-ben;
- a szerkesztett jelenet elemeinek láthatósága, csoportokkal.

## Parancsok (Go 1.23)

```sh
go mod tidy
go build -o obs_bridge.exe .
go vet ./...
go test ./...
go test ./internal/server -run TestNev     # egyetlen teszt
go test -tags screenshots ./tools/screenshots   # a docs/images képernyőképek újragenerálása (fej nélküli Edge)

obs_bridge.exe                              # kézi futtatás, konzolra is naplóz
obs_bridge.exe install | uninstall | start | stop   # Windows szolgáltatás (rendszergazdaként)
```

A beállításokat nem parancssori kapcsolók adják meg: a webfelületen szerkeszthetők, és egy JSON konfigfájlba kerülnek.

## Architektúra

```
Böngésző --HTTPS REST (/api/*)--> Go szerver --goobs (obs-websocket v5, titkosítatlan)--> OBS (másik gép)
         <--SSE (/api/events)----             <--OBS események--------------------------
```

- `internal/obs`: kapcsolat az OBS-hez a `github.com/andreykaipov/goobs` klienssel. Ha az OBS nem érhető el, folyamatosan újrapróbálkozik (2 mp-től növekvő, legfeljebb 30 mp-es szünetekkel). Az OBS eseményeiből mutexszel védett állapot-gyorsítótárat tart fenn. Az OBS cím vagy jelszó módosításakor azonnal újracsatlakozik.
- `internal/server`: HTTP routing (`http.ServeMux`, Go 1.22+ mintákkal), SSE hub és cookie-alapú munkamenet-kezelés. Az SSE minden változáskor a teljes állapotot küldi JSON-ként.
- `web/static`: vanilla HTML/JS/CSS, nincs build lépés, `embed.FS`-sel a binárisba ágyazva. Sötét téma, egy vezérlő oldal és egy külön Beállítások oldal.
- Szolgáltatásmód: `golang.org/x/sys/windows/svc`. LocalService fiókkal fut, automatikusan és késleltetve indul. Az `install` írási jogot ad a szolgáltatásnak az exe mappájára, és tűzfalszabályt vesz fel a porthoz.

## Adatok és biztonság

- **Minden adat az exe mellett van:** a JSON konfig, a munkamenetek, a tanúsítvány, az `obs_bridge.log` (kb. 5 MB-onként forgatva) és egy zároló fájl, amely megakadályozza, hogy egy mappából két példány fusson egyszerre. Ha a mappa nem írható, a program hibaüzenettel leáll, és nem keres más helyet.
- **HTTPS:** alapértelmezés a 8443-as port minden címen. Ha nincs megadva saját cert/key, a program első indításkor önaláírt tanúsítványt generál és elment. A port vagy a tanúsítvány változása csak újraindítás után érvényes.
- **Jelszavak:** a felületi jelszó bcrypt hash-ként, az OBS jelszó gépszintű DPAPI-val titkosítva kerül a konfigba. Gépszintű, mert a kézi futtatás és a szolgáltatás más fiókkal fut, de ugyanazt a konfigot olvassa.
- **Első indítás:** véletlen felületi jelszó készül, amely a konzolon és a naplóban jelenik meg.
- **Munkamenet:** 30 napig él, használat közben meghosszabbodik, és újraindítás után is megmarad (a tokenek hash-ként tárolódnak). Jelszócserekor minden más munkamenet megszűnik.
- **Azonosítás UUID alapján:** az elrejtett jeleneteket és audio forrásokat a konfig OBS UUID szerint tárolja, nem név szerint.
- **OBS nélkül is fut:** ha az OBS nem érhető el, az állapotban `connected:false` szerepel, a parancsok 503-as hibát adnak, a felület pedig piros sávot mutat.

## Tesztelés

Az OBS-réteget a tesztek egy hamis, obs-websocket-et utánzó szerverrel ellenőrzik. A végső próba valódi OBS-sel történik.
