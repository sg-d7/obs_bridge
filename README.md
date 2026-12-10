# OBS Bridge

Magyar változat · [English version](README.en.md)

Az OBS Bridge egy Windowsos program, amely böngészőből vezérelhetővé teszi egy **másik gépen futó OBS-t** a helyi hálózaton. Telefonról, tabletről vagy laptopról egyszerre 1–3 ember használhatja, közös jelszóval.

Mit lehet vele csinálni:
- jelenetet váltani (Stúdió módban az előnézetet állítja, és van „Átmenet” gomb);
- streamet és felvételt indítani és leállítani; leállítás előtt megerősítést kér;
- a felvételt szüneteltetni;
- látni a stream és a felvétel időtartamát, valamint a rögzített fájl nevét;
- audio forrásokat némítani és a hangerejüket dB-ben állítani;
- a szerkesztett jelenet elemeit (a csoportokéit is) ki-be kapcsolni.

```
Böngésző ──HTTPS──> OBS Bridge (ez a program) ──obs-websocket──> OBS (másik gép)
```

---

## 1. Előkészületek

### Az OBS gépén

1. OBS Studio **30 vagy újabb** kell; ebben az obs-websocket 5.3+ már benne van.
2. Az OBS-ben: **Eszközök → WebSocket szerver beállításai**:
   - kapcsold be a **WebSocket szerver engedélyezése** opciót;
   - a port maradhat **4455**;
   - kapcsold be a **Hitelesítés** opciót, és jegyezd fel a jelszót (a **Kapcsolódási adatok megjelenítése** gombbal látható).
3. A Windows tűzfal engedje be a 4455-ös portot a helyi hálóról. Az OBS ezt általában első indításkor megkérdezi.
4. Jegyezd fel az OBS gépének IP-címét (pl. `ipconfig` → IPv4-cím).

### A bridge gépén

- Windows 10 vagy 11.
- Egy **írható mappa** a programnak, pl. `C:\obs_bridge`. Minden adat az exe mellé kerül. Ne a `C:\Program Files` alá tedd, mert oda alapból nem írhat.

A bridge futhat az OBS gépén is. Ilyenkor az OBS címe `127.0.0.1:4455`.

---

## 2. Futtatási módok

A program egyetlen `obs_bridge.exe` fájl. Kétféleképpen futtatható.

### a) Kézi (konzolos) futtatás – kipróbáláshoz

Nyiss egy parancssort a mappában, és indítsd el:

```
cd C:\obs_bridge
obs_bridge.exe
```

- A napló a konzolra és az `obs_bridge.log` fájlba is kerül.
- Leállítás: **Ctrl+C**.
- Csak addig fut, amíg a parancssor ablaka nyitva van.

### b) Windows szolgáltatásként – tartós használatra

Szolgáltatásként a bridge a Windows indulásakor magától elindul, bejelentkezés nélkül is. Ha leáll, a Windows újraindítja.

A parancsokat **rendszergazdaként** megnyitott parancssorban kell futtatni: Start menü → „cmd” → jobb klikk → *Futtatás rendszergazdaként*.

```
cd C:\obs_bridge
obs_bridge.exe install     telepítés szolgáltatásként
obs_bridge.exe start       indítás
obs_bridge.exe stop        leállítás
obs_bridge.exe uninstall   eltávolítás
```

Az `install` a következőket végzi el:
- regisztrálja az `obs_bridge` nevű szolgáltatást. A korlátozott jogú **LocalService** fiókkal fut, és késleltetett automatikus indítású;
- beállítja, hogy leállás után a Windows 5, 10, majd 30 másodperc múlva újraindítsa;
- írási jogot ad a szolgáltatásnak a program mappájára;
- tűzfalszabályt vesz fel a felület portjára (alapból 8443), a **Privát** és a **Tartományi** hálózati profilra.

> Ha a gép hálózata „Nyilvános” profilú, a tűzfalszabály nem érvényes rá. Ilyenkor a Windows hálózati beállításaiban állítsd a hálózatot **Privátra**.

Az `install` újra is futtatható, például ha áthelyezted az exe-t vagy megváltoztattad a portot.

Az `uninstall` törli a szolgáltatást és a tűzfalszabályt. A mappában lévő adatokhoz (konfig, tanúsítvány, napló) nem nyúl.

Szolgáltatásként nincs konzol: minden a naplófájlba kerül.

> **Ne futtasd egyszerre** a kézi és a szolgáltatásos példányt ugyanabból a mappából. A második példány hibaüzenettel leáll, mert a mappát egy zároló fájl védi.

### Kilépési kódok

| Kód | Jelentés |
|---|---|
| 0 | rendben |
| 1 | hiba (pl. nincs rendszergazdai jog, nem írható mappa, már fut egy példány, hibás konfig) |
| 2 | ismeretlen parancs; a program kiírja a használati útmutatót |

---

## 3. Első indítás

1. Indítsd el a programot kézzel vagy szolgáltatásként (`install`, majd `start`).
2. **Keresd meg a felület jelszavát.** Első indításkor a program véletlen jelszót generál, és kiírja:
   - kézi futtatásnál a konzolra;
   - mindkét esetben az `obs_bridge.log` fájlba, egy ilyen sorban:
     ```
     level=WARN msg="ELSŐ INDÍTÁS – a felület jelszava, jegyezd fel" jelszó=...
     ```
3. Nyisd meg böngészőben a felületet:
   - ugyanazon a gépen: `https://localhost:8443`;
   - másik eszközről: `https://<a bridge gépének IP-címe>:8443`.
4. **A böngésző figyelmeztet, hogy a tanúsítvány nem megbízható.** Ez várható, mert a program saját, önaláírt tanúsítványt használ. Eszközönként egyszer kell elfogadni (pl. Chrome: *Speciális → Tovább*). Saját tanúsítványt is megadhatsz, lásd a 4. pontot.
5. Lépj be a jelszóval.
6. A program a **Beállítások** oldalra visz, mert még nincs megadva az OBS. Írd be:
   - **OBS címe:** `IP:port`, pl. `192.168.1.10:4455`;
   - **OBS WebSocket jelszó:** az OBS-ben látott jelszó.
7. Mentés után a bridge azonnal csatlakozik. A fejléc zöld „OBS kapcsolódva” felirata jelzi, hogy sikerült.
8. Ajánlott: a Beállítások oldalon **cseréld le a generált jelszót** egy megjegyezhetőre.

---

## 4. A felület használata

### Vezérlő oldal (`/`)

- **Fejléc:** a kapcsolat állapota és az élő jelenet neve. Itt vannak a *Beállítások* és a *Kijelentkezés* gombok.
- **Piros sáv:** nincs kapcsolat az OBS-sel, mellette az ok. Ilyenkor a vezérlők le vannak tiltva. A bridge magától újra és újra próbálkozik (2 mp-től növekvő, legfeljebb 30 mp-es szünetekkel).
- **Stream / Felvétel:**
  - indítás egy gombnyomással, leállítás megerősítés után;
  - futás közben látszik az eltelt idő;
  - felvételnél van **Szünet / Folytatás** gomb, és látszik a rögzített fájl neve.
- **Jelenetek:**
  - a piros keretes jelenet az élő;
  - **Stúdió módban** (ha az OBS-ben be van kapcsolva) a jelenetgomb az *előnézetet* állítja (zöld keret), és az **Átmenet → élő** gomb küldi élőbe.
- **Elemek:**
  - a *szerkesztett* jelenet forrásai kapcsolókkal: Stúdió módban ez az előnézeti, egyébként az élő jelenet;
  - a csoportok elemei behúzva jelennek meg;
  - a beágyazott jeleneteket a felület nem bontja ki.
- **Audio:**
  - minden hanggal rendelkező forrás, a globálisak is (asztali hang, mikrofon);
  - **Némítás** gomb;
  - hangerő-csúszka −60…0 dB között. A legalsó állás „−∞”, vagyis teljes csend.

Minden változás, az OBS-ben végzett is, **azonnal** megjelenik minden nyitott felületen.

### Beállítások oldal (`/beallitasok`)

| Rész | Mire jó |
|---|---|
| **OBS kapcsolat** | Az OBS címe és jelszava. Mentéskor azonnal újracsatlakozik. Ha a jelszó mezőt üresen hagyod, a mentett jelszó marad. |
| **Elrejtés a vezérlő oldalon** | Jelenetek (pl. segédjelenetek) és audio források elrejtése. Átnevezés után is rejtve maradnak. Az élő jelenet neve a fejlécben akkor is látszik, ha el van rejtve. |
| **Felületi jelszó** | Jelszócsere. A jelenlegi jelszó kell hozzá, az új legalább 8 karakter. Csere után **minden más eszköz kijelentkezik**. |
| **Port és tanúsítvány** | A felület HTTPS portja és saját tanúsítvány (PEM fájlok útvonala). Csak **a bridge újraindítása után** lép életbe; addig sárga sáv jelzi. |

**Port módosítása:**
1. Mentsd el az új portot.
2. Rendszergazdaként futtasd újra: `obs_bridge.exe install`. Ez frissíti a tűzfalszabályt.
3. Indítsd újra: `obs_bridge.exe stop`, majd `obs_bridge.exe start` (kézi futtatásnál Ctrl+C, majd újraindítás).

**Saját tanúsítvány** (pl. `mkcert`-tel készített):
- Add meg a tanúsítvány és a kulcs fájljának útvonalát. A relatív útvonal a program mappájához képest értendő.
- A bridge csak betölthető tanúsítványt ment el.
- Ha induláskor a megadott fájl már nem tölthető be, a program hibával leáll. Ilyenkor javítsd a fájlt, vagy töröld az útvonalakat a `config.json`-ból.
- Ha mindkét mező üres, az önaláírt tanúsítvány marad érvényben.

### Munkamenet

A belépés 30 napig él, és használat közben meghosszabbodik. A program újraindítása után is megmarad. A *Kijelentkezés* csak az adott eszközt jelentkezteti ki.

---

## 5. Fájlok a program mappájában

| Fájl | Tartalom |
|---|---|
| `obs_bridge.exe` | maga a program; a felület bele van építve |
| `config.json` | beállítások: port, tanúsítvány, OBS cím, elrejtések, jelszavak titkosítva vagy hash-elve |
| `sessions.json` | a belépett eszközök munkamenetei (csak hash-ek) |
| `cert.pem`, `key.pem` | az önaláírt tanúsítvány (első indításkor készül) |
| `obs_bridge.log` (+ `.1`–`.3`) | napló; kb. 5 MB-onként forog, 3 régi példány marad |
| `obs_bridge.lock` | zároló fájl; megakadályozza, hogy két példány fusson |

- **Az OBS jelszava a gépre kötve van titkosítva** (Windows DPAPI). Ha a mappát másik gépre másolod, a jelszót a Beállítások oldalon újra meg kell adni; erre a felület figyelmeztet.
- **Biztonsági mentéshez** elég a `config.json`-t elmenteni.

---

## 6. Hibaelhárítás

| Jelenség | Teendő |
|---|---|
| „az adatmappa nem írható” | Helyezd a programot írható mappába, pl. `C:\obs_bridge`. |
| „ebből a mappából már fut egy obs_bridge példány” | Már fut egy példány (lehet, hogy szolgáltatásként). Állítsd le, vagy használd azt. |
| „hibás konfigfájl” | A `config.json` hibás JSON. Javítsd, vagy nevezd át, és indításkor a program újat készít (ilyenkor a beállításokat újra kell adni). |
| „a saját tanúsítvány nem tölthető be” | Javítsd a fájlokat, vagy töröld a `config.json` `tls` részéből az útvonalakat. |
| A felület más eszközről nem érhető el | Ellenőrizd a tűzfalszabályt (`install` rendszergazdaként), és hogy a hálózat **Privát** profilú-e. A címben `https://` kell, és a jó port. |
| „Nem sikerült csatlakozni az OBS-hez” | Fut az OBS? Be van kapcsolva a WebSocket szerver? Jó az IP és a port? Az OBS gépének tűzfala átengedi a 4455-öt? |
| „Hibás OBS jelszó.” | Add meg újra az OBS WebSocket jelszavát a Beállítások oldalon. |
| „Nem támogatott OBS verzió” | Frissítsd az OBS-t legalább 30-as verzióra. |
| Az OBS jelszót újra meg kell adni | A konfigot másik gépről másoltad (DPAPI). Add meg újra a jelszót. |
| A szolgáltatás elindul, majd leáll | Nézd meg az `obs_bridge.log` végét: oda kerül az indítási hiba. |
| Elfelejtett felületi jelszó | Lásd lent. |

### Elfelejtett felületi jelszó

1. Állítsd le a bridge-et (`obs_bridge.exe stop` vagy Ctrl+C).
2. A `config.json`-ban a `"passwordBcrypt"` értékét írd át üresre: `"passwordBcrypt": ""`.
3. Ha minden eszközt ki akarsz jelentkeztetni, töröld a `sessions.json`-t is.
4. Indítsd el újra. A program új jelszót generál, és kiírja a konzolra és a naplóba, mint első indításkor.

---

## 7. Fejlesztőknek

```
go build -o obs_bridge.exe .
go vet ./...
go test ./...
```

- A tesztek valódi OBS nélkül, egy hamis obs-websocket szerverrel futnak.
- A követelmények a `spec.md`-ben vannak, a tervezési döntések a `docs/dontesek.md`-ben, a fejlesztési jegyzetek a `CLAUDE.md`-ben. A forráskód részletes leírása: [`docs/forraskod.md`](docs/forraskod.md) (angolul: [`docs/source-code.md`](docs/source-code.md)).
