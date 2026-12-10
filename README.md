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

## A rendszer felépítése

A rendszernek három szereplője van:
- **az OBS**, egy gépen;
- **a bridge** (`obs_bridge.exe`), egy Windowsos gépen;
- **a kliensek**: a felhasználók böngészői telefonon, tableten vagy laptopon.

A kliensek **soha nem kapcsolódnak közvetlenül az OBS-hez**: mindig a bridge-en keresztül vezérelnek.

### Hálózati kép

```mermaid
flowchart LR
    subgraph KL["Kliensek – bármely eszköz a helyi hálón"]
        direction TB
        K1["Telefon<br/>(böngésző)"]
        K2["Tablet<br/>(böngésző)"]
        K3["Laptop<br/>(böngésző)"]
    end

    subgraph BG["Bridge gép – Windows"]
        direction TB
        B["obs_bridge.exe<br/>HTTPS szerver, 8443-as port"]
        D[("Adatmappa az exe mellett<br/>config.json, sessions.json,<br/>cert.pem, obs_bridge.log")]
        B --- D
    end

    subgraph OG["OBS gép"]
        O["OBS Studio 30+<br/>beépített obs-websocket<br/>4455-ös port"]
    end

    K1 -- "HTTPS (titkosított)<br/>jelszavas belépés" --> B
    K2 -- "HTTPS" --> B
    K3 -- "HTTPS" --> B
    B -- "WebSocket (obs-websocket v5)<br/>OBS jelszóval" --> O
```

| Kapcsolat | Ki kezdeményezi | Protokoll és port | Védelem | Tűzfal |
|---|---|---|---|---|
| Kliens → bridge | a böngésző | HTTPS, alapból **8443** | TLS titkosítás; felületi jelszó, utána munkamenet-süti | a bridge gépén bejövő szabály kell (az `install` felveszi) |
| Bridge → OBS | a bridge | WebSocket, alapból **4455** | OBS WebSocket jelszó (kihívás-válasz alapú, a jelszó nem megy át a hálón); a forgalom **nem titkosított**, ezért csak megbízható helyi hálón használd | az OBS gépén bejövő szabály kell a 4455-ös portra |

- **Csak a bridge-nek kell elérnie az OBS-t.** A klienseknek elég a bridge címét ismerniük; az OBS gép címe és jelszava a bridge konfigjában van.
- **A bridge és az OBS lehet ugyanazon a gépen.** Ilyenkor az OBS címe `127.0.0.1:4455`, és az OBS portját nem kell megnyitni a hálózat felé.
- **Egyszerre 1–3 kliens** használhatja a felületet, közös jelszóval. Minden kliens ugyanazt az állapotot látja.

### Hogyan kapcsolódik a bridge az OBS-hez

```mermaid
sequenceDiagram
    participant B as Bridge
    participant O as OBS (obs-websocket)
    B->>O: kapcsolódás (cím a Beállításokból)
    O-->>B: kihívás a hitelesítéshez
    B->>O: válasz az OBS jelszóval számolva
    alt rossz jelszó
        O-->>B: elutasítás
        Note over B: hiba a felületen: Hibás OBS jelszó
    else jó jelszó
        O-->>B: elfogadva
        B->>O: verzió lekérése (legalább OBS 30 kell)
        B->>O: jelenetek, Stúdió mód, audio források, elemek, stream és felvétel lekérése
        O-->>B: aktuális állapot
        Note over B: innentől kapcsolódva
        loop amíg a kapcsolat él
            O-)B: események, pl. jelenetváltás, némítás, felvétel indul
        end
    end
```

1. A bridge indításkor és az OBS beállítások mentésekor kapcsolódik.
2. Bejelentkezik az OBS jelszavával, és ellenőrzi az OBS verzióját.
3. Lekéri a teljes állapotot. Csak ezután jelzi a felület, hogy kapcsolódva van.
4. Ezután az OBS **magától értesíti** a bridge-et minden változásról. Ezt a bridge egy saját tárolt állapotban vezeti, és innen szolgálja ki a klienseket.
5. Ha az OBS nem érhető el vagy a kapcsolat megszakad, a bridge **folyamatosan újrapróbálkozik**: 2 másodperctől növekvő, legfeljebb 30 másodperces szünetekkel. Megszakadás után az első próba azonnal történik. Közben a felület piros sávval jelzi a hiba okát.

### Hogyan kapcsolódnak a kliensek a bridge-hez

```mermaid
sequenceDiagram
    actor F as Felhasználó
    participant K as Böngésző
    participant B as Bridge
    participant O as OBS
    F->>K: megnyitja a bridge címét (https, 8443-as port)
    K->>B: oldal kérése
    B-->>K: nincs belépve, ezért a belépési oldal
    F->>K: jelszó megadása
    K->>B: belépés
    B-->>K: munkamenet-süti (30 napig él)
    K->>B: vezérlő oldal
    K->>B: élő frissítési csatorna megnyitása (nyitva marad)
    B-->>K: teljes állapot
    F->>K: jelenetgomb megnyomása
    K->>B: parancs: jelenetváltás
    B->>O: jelenetváltási kérés
    O-->>B: rendben
    B-->>K: válasz az új állapottal
    O-)B: esemény: megváltozott az élő jelenet
    B--)K: új állapot minden nyitott böngészőnek
```

1. **Belépés.** A böngésző HTTPS-en éri el a bridge-et. Az első alkalommal el kell fogadni az önaláírt tanúsítványt. Belépés után a böngésző egy munkamenet-sütit kap, így 30 napig nem kell újra belépni.
2. **Élő frissítés.** A vezérlő oldal megnyit egy folyamatosan nyitva maradó csatornát (Server-Sent Events). Ezen a bridge először a teljes állapotot küldi el, majd **minden változáskor újra**, akár a felületről, akár közvetlenül az OBS-ben történt.
3. **Parancsok.** Egy gombnyomás egy rövid HTTPS kérés a bridge-nek, amely továbbítja az OBS-nek. A változás az OBS eseményén keresztül **minden nyitott böngészőben** megjelenik, nem csak abban, amelyikben megnyomták.
4. **Megszakadás.** Ha a böngésző kapcsolata megszakad (pl. telefon alvó mód), magától újracsatlakozik, és ilyenkor először a teljes aktuális állapotot kapja meg. Így semmi nem vész el.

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

<p align="center"><img src="docs/images/belepes.png" width="260" alt="A belépési oldal telefonon"></p>

*A belépési oldal telefonon: egyetlen jelszómező és a „Belépés” gomb. Hibás jelszónál a mező alatt hibaüzenet jelenik meg.*

---

## 4. A felület használata

### Vezérlő oldal (`/`)

> A képernyőképek példaadatokkal készültek: a stream és a felvétel fut, a „Kamera” jelenet élő. A képek a `go test -tags screenshots ./tools/screenshots` paranccsal újragenerálhatók.

<p align="center"><img src="docs/images/vezerlo-telefon.png" width="320" alt="A vezérlő oldal telefonon"></p>

A vezérlő oldal telefonon, felülről lefelé:

1. **Fejléc:**
   - a zöld „OBS kapcsolódva” felirat jelzi, hogy él a kapcsolat; mellette a *Beállítások* és a *Kijelentkezés* gomb;
   - alatta az élő jelenet neve („Élő: Kamera”). Szélesebb képernyőn ez is az első sorba kerül.
2. **Stream kártya:**
   - a piros keret és az „ÉLŐ” felirat jelzi, hogy a stream fut;
   - alatta az eltelt idő (01:23:45);
   - a „Stream leállítása” gomb előbb megerősítést kér.
3. **Felvétel kártya:**
   - a „FELVÉTEL” felirat, az eltelt idő és a rögzített fájl neve (mappa nélkül);
   - a „Szünet” gombbal a felvétel szüneteltethető. Szüneteltetve a gomb „Folytatás” lesz, és az idő nem lép.
4. **Jelenetek:**
   - a piros keretes gomb az élő jelenet; egy másik gomb megnyomása azonnal élőbe küldi azt;
   - a „Segéd: feliratok” jelenet azért nem látszik, mert a Beállításokban el van rejtve.
5. **Elemek · Kamera:**
   - a szerkesztett jelenet forrásai; a zöld kapcsoló jelzi, hogy az elem látható;
   - az „Alsó harmad” csoport (félkövér), alatta behúzva a csoport elemei. Az „Előadás címe” most el van rejtve.
6. **Audio:**
   - a „Mikrofon” −6 dB-en szól;
   - az „Asztali hang” némítva van: a gomb piros „Némítva”, a név és az érték áthúzott;
   - a csúszkával a hangerő −60 és 0 dB között állítható.

<p align="center"><img src="docs/images/vezerlo-asztali.png" width="720" alt="A vezérlő oldal asztali gépen"></p>

*Asztali gépen ugyanez az oldal szélesebb elrendezésben: a két kimenet egymás mellett, a jelenetek egy sorban.*

A felület részei röviden:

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

#### Stúdió módban

<p align="center"><img src="docs/images/studio-mod.png" width="320" alt="A vezérlő oldal Stúdió módban"></p>

Ha az OBS-ben be van kapcsolva a Stúdió mód:
- a „Jelenetek” mellett zöld **„Stúdió mód”** címke jelenik meg;
- **a jelenetgomb nem élőbe küld, hanem az előnézetet állítja.** A képen a „Prezentáció” az előnézet (zöld keret), az élő továbbra is a „Kamera” (piros keret);
- az **„Átmenet → élő”** gomb küldi az előnézetet élőbe, az OBS-ben beállított átmenettel;
- az „Elemek” lista az előnézeti jelenetet mutatja („Elemek · Prezentáció”), így élesítés előtt be lehet állítani, mi látsszon rajta.

#### Ha nincs kapcsolat az OBS-sel

<p align="center"><img src="docs/images/nincs-kapcsolat.png" width="320" alt="A vezérlő oldal OBS kapcsolat nélkül"></p>

Ha az OBS nem érhető el (pl. nem fut, vagy hibás a cím):
- **a fejlécben piros „Nincs OBS kapcsolat” felirat látható,** alatta piros sávban az ok, itt: „Nem sikerült csatlakozni az OBS-hez”;
- **a gombok le vannak tiltva,** a jelenet-, elem- és audiolisták üresek;
- **a bridge a háttérben folyamatosan újrapróbálkozik.** Amint az OBS elérhető, a sáv eltűnik és a lista visszatér, frissítés nélkül.

### Beállítások oldal (`/beallitasok`)

| Rész | Mire jó |
|---|---|
| **OBS kapcsolat** | Az OBS címe és jelszava. Mentéskor azonnal újracsatlakozik. Ha a jelszó mezőt üresen hagyod, a mentett jelszó marad. |
| **Elrejtés a vezérlő oldalon** | Jelenetek (pl. segédjelenetek) és audio források elrejtése. Átnevezés után is rejtve maradnak. Az élő jelenet neve a fejlécben akkor is látszik, ha el van rejtve. |
| **Felületi jelszó** | Jelszócsere. A jelenlegi jelszó kell hozzá, az új legalább 8 karakter. Csere után **minden más eszköz kijelentkezik**. |
| **Port és tanúsítvány** | A felület HTTPS portja és saját tanúsítvány (PEM fájlok útvonala). Csak **a bridge újraindítása után** lép életbe; addig sárga sáv jelzi. |

<p align="center"><img src="docs/images/beallitasok.png" width="320" alt="A Beállítások oldal"></p>

A képen látható:
- **Felül sárga sáv:** a port meg lett változtatva (9443), de ez csak a bridge újraindítása után érvényes. Az újraindításig minden oldalon látszik.
- **OBS kapcsolat:** a mentett OBS cím. A jelszó mező mindig üresen jelenik meg, a mentett jelszót a program nem küldi vissza a böngészőnek.
- **Elrejtés a vezérlő oldalon:**
  - az OBS összes jelenete és audio forrása megjelenik;
  - a „Segéd: feliratok” be van jelölve, ezért nem látszik a vezérlő oldalon;
  - a lista csak akkor teljes, ha a bridge kapcsolódva van az OBS-hez.
- **Felületi jelszó:** jelenlegi jelszó, majd kétszer az új.
- **Port és tanúsítvány:** a sárga figyelmeztetés emlékeztet, hogy portváltás után az `obs_bridge.exe install` parancsot újra kell futtatni, különben a tűzfal nem engedi be az új portot.

Mindegyik részt a saját „Mentés” gombja menti; a többi rész ettől nem változik.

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
