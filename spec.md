# Specifikáció: OBS Bridge – távoli OBS vezérlés webfelületről

> A repó jelenleg csak a `CLAUDE.md`-t és a `docs/dontesek.md`-t tartalmazza, kód még nincs. A döntések a `docs/dontesek.md` D1–D35 pontjaira hivatkoznak. A **Feltételezés** jelölésű pontok javasolt alapértékek, amelyeket külön nem egyeztettünk.
>
> Jelölések: **KELL** = MUST, **AJÁNLOTT** = SHOULD, **LEHET** = MAY.

## Probléma

Az OBS-t egy másik gépen kezelik. A streamet vagy a felvételt futtató személy (vagy egy segítője) nem mindig ül az OBS gép előtt, mégis jelenetet kellene váltania, hangot némítania, forrásokat ki-be kapcsolnia, illetve indítania és leállítania a streamet vagy a felvételt. Ehhez most oda kell mennie a géphez, vagy távoli asztalt kell használnia, ami telefonon nehézkes. Olyan, telefonon is kényelmes, jelszóval védett webfelületre van szükség a helyi hálón, amely mindig az OBS valós állapotát mutatja.

## Célok és nem célok

**Célok**
- Egyetlen OBS 30+ példány vezérlése a helyi háló egy másik gépéről, böngészőből, HTTPS-en.
- Jelenetváltás (Stúdió módban is), stream és felvétel kezelése (szüneteltetéssel), audio némítás és hangerő, jelenetelemek láthatósága.
- Élő állapot: az OBS-ben végzett változás a felületen is azonnal látszik, minden eszközön.
- Egyetlen Windows futtatható fájl, kézzel indítva vagy szolgáltatásként.
- Minden beállítás a webfelületen szerkeszthető.

**Nem célok**
- Több OBS példány vezérlése.
- Internetes elérés, felhasználói fiókok, jogosultsági szintek.
- Átmenet kiválasztása, a Stúdió mód kapcsolása, visszajátszási puffer, virtuális kamera.
- Élő hangszintmérő (VU méter).
- Beágyazott jelenetek kibontása, más OBS beállítások (pl. szűrők, kimenet) szerkesztése.
- A bridge és az OBS közötti kapcsolat titkosítása (az obs-websocket nem támogatja).
- Nem Windows platformok támogatása.

## Szójegyzék

- **Bridge:** ez a program; a böngésző és az OBS között közvetít.
- **Felület:** a bridge által kiszolgált weboldal (vezérlő oldal + Beállítások oldal).
- **Munkamenet:** egy böngésző bejelentkezett állapota a felületen, amelyet egy cookie-ban tárolt véletlen token azonosít; nem azonos az OBS kapcsolattal.
- **OBS kapcsolat:** a bridge obs-websocket v5 kapcsolata az OBS-hez.
- **Élő jelenet:** az OBS „Program” jelenete.
- **Előnézeti jelenet:** Stúdió módban az OBS „Preview” jelenete; Stúdió mód nélkül nincs ilyen.
- **Szerkesztett jelenet:** Stúdió módban az előnézeti, egyébként az élő jelenet; a felület ennek az elemeit mutatja.
- **Elem:** egy jelenetben szereplő forrás (scene item), amely láthatóvá vagy rejtetté tehető.
- **Audio forrás:** olyan OBS input, amelynek van hangereje.
- **Elrejtett jelenet / audio forrás:** amelyet a felület a beállítások szerint nem jelenít meg; az OBS-ben nem változik semmi.
- **Adatmappa:** az exe mappája, itt van a konfig, a munkamenetek, a tanúsítvány és a napló.

## Felhasználói történetek (User stories)

1. Mint operátor, szeretnék telefonról jelenetet váltani, hogy ne kelljen az OBS géphez mennem.
2. Mint operátor, szeretném Stúdió módban előbb az előnézetet beállítani, majd egy gombbal élőbe küldeni, hogy ellenőrzötten váltsak.
3. Mint operátor, szeretném indítani és leállítani a streamet és a felvételt, és látni, mióta mennek, hogy kézben tartsam az adást.
4. Mint operátor, szeretném, hogy leállítás előtt a felület rákérdezzen, hogy egy véletlen érintés ne szakítsa meg az adást.
5. Mint operátor, szeretném a felvételt szüneteltetni és folytatni, hogy a szünetek ne kerüljenek a felvételbe.
6. Mint operátor, szeretném látni a felvétel fájlnevét, hogy később megtaláljam.
7. Mint operátor, szeretném némítani és állítani az audio forrásokat dB-ben, ahogy az OBS keverőben megszoktam.
8. Mint operátor, szeretném a szerkesztett jelenet elemeit (csoportokon belül is) ki-be kapcsolni, hogy például feliratot vagy kamerát mutassak vagy elrejtsek.
9. Mint operátor, szeretném, hogy ha valaki az OBS-ben vagy egy másik eszközön változtat, az nálam is azonnal látsszon, hogy ne dolgozzak elavult állapottal.
10. Mint üzemeltető, szeretném a bridge-et Windows szolgáltatásként telepíteni, hogy a gép indulásakor magától fusson.
11. Mint üzemeltető, szeretném az OBS címét, a jelszavakat, a portot és az elrejtett elemeket a felületen beállítani, hogy ne kelljen fájlt szerkesztenem.
12. Mint üzemeltető, szeretném, hogy a felület jelszóval és HTTPS-sel védett legyen, hogy a helyi hálón más ne vezérelhesse az OBS-t.

## Követelmények

### K1. Indítás, futtatási módok, adatmappa
- K1.1 A bridge **KELL**, hogy egyetlen `obs_bridge.exe` legyen, amelyben a felület fájljai be vannak ágyazva.
- K1.2 Argumentum nélkül indítva a bridge **KELL**, hogy konzolos módban fusson, és a naplót a konzolra is kiírja.
- K1.3 A bridge **KELL**, hogy támogassa az `install`, `uninstall`, `start`, `stop` parancsokat. Rendszergazdai jog nélkül ezek **KELL**, hogy érthető hibaüzenettel, nem nulla kilépési kóddal álljanak le.
- K1.4 Az `install` **KELL**, hogy:
  - regisztrálja az `obs_bridge` nevű szolgáltatást LocalService fiókkal, késleltetett automatikus indítással;
  - beállítsa, hogy leállás után a Windows újraindítsa;
  - írási jogot adjon a LocalService fióknak az adatmappára;
  - felvegyen egy bejövő tűzfalszabályt a konfigban szereplő TCP portra.
  - Feltételezés: a tűzfalszabály a Privát és a Tartományi hálózati profilra vonatkozik.
- K1.5 Az `uninstall` **KELL**, hogy eltávolítsa a szolgáltatást és a tűzfalszabályt, de az adatmappában lévő fájlokat ne törölje.
- K1.6 Indításkor, ha az adatmappa nem írható, a bridge **KELL**, hogy hibaüzenettel leálljon, amely megnevezi a mappát és javasol egy írható helyet (pl. `C:\obs_bridge`). Más mappába **NEM** eshet vissza.
- K1.7 Ha az adatmappából már fut egy példány (zároló fájl: `obs_bridge.lock`), a második példány **KELL**, hogy hibaüzenettel, nem nulla kilépési kóddal álljon le, és ne módosítson semmilyen fájlt.
- K1.8 A napló **KELL**, hogy az `obs_bridge.log` fájlba kerüljön.
  - kb. 5 MB után a fájl forgatódik, és legalább 3 régebbi példány megmarad (Feltételezés: 3);
  - jelszó, munkamenet-token vagy annak hash-e **NEM** kerülhet a naplóba, kivéve a K3.2 szerinti generált jelszót.

### K2. Konfiguráció
- K2.1 A beállítások egy `config.json` fájlban tárolódnak az adatmappában. A fájlnak verziószámmal (`"version": 1`) **KELL** rendelkeznie.
- K2.2 A konfig tartalma:
  - port (alapértelmezés: 8443);
  - saját tanúsítvány és kulcs elérési útja (opcionális);
  - OBS cím (`host:port`);
  - OBS jelszó, gépszintű DPAPI-val titkosítva, base64 kódolással;
  - felületi jelszó bcrypt hash-e;
  - az elrejtett jelenetek UUID-listája;
  - az elrejtett audio források UUID-listája.
- K2.3 Ha a `config.json` nem létezik, a bridge **KELL**, hogy létrehozza az alapértékekkel. Hibás JSON esetén **KELL**, hogy hibaüzenettel leálljon, és ne írja felül a fájlt.
- K2.4 Ha az OBS jelszó nem fejthető vissza (pl. a konfigot másik gépre másolták), a bridge **KELL**, hogy elinduljon, a felületen jelezze, hogy az OBS jelszót újra meg kell adni, és addig ne próbáljon OBS-hez csatlakozni.
- K2.5 A konfig írása **KELL**, hogy atomikus legyen: ideiglenes fájlba ír, majd átnevezi, így egy félbeszakadt írás nem rontja el a fájlt.

### K3. Hitelesítés és munkamenetek
- K3.1 A `/login` oldal és a statikus belépési erőforrások kivételével minden oldalhoz és API-hoz érvényes munkamenet **KELL**. Ennek hiányában az oldalak a `/login`-ra irányítanak át, az API-k 401-et adnak.
- K3.2 Ha a konfigban nincs felületi jelszó, a bridge **KELL**, hogy induláskor generáljon egy véletlen jelszót (Feltételezés: 16 karakter, betűk és számok), elmentse a hash-ét, és a jelszót egyszer kiírja a konzolra és a naplóba.
- K3.3 Sikeres belépéskor a bridge **KELL**, hogy 32 bájtos véletlen tokent adjon egy `Secure`, `HttpOnly`, `SameSite=Strict` cookie-ban. A tokennek csak a SHA-256 hash-e kerül a `sessions.json` fájlba.
- K3.4 A munkamenet **KELL**, hogy 30 napig érvényes legyen az utolsó használattól számítva, és a bridge újraindítása után is megmaradjon. Lejárt munkamenet nem fogadható el, és **AJÁNLOTT** induláskor törölni.
- K3.5 Rossz jelszó esetén a válasz **KELL**, hogy általános hibaüzenet legyen, és ne jöjjön létre munkamenet. Találgatás elleni korlátozás nincs (D18).
- K3.6 A kijelentkezés **KELL**, hogy törölje az adott munkamenetet. Ismételt kijelentkezés hiba nélkül ugyanazt eredményezi.
- K3.7 Jelszócseréhez meg **KELL** adni a jelenlegi jelszót. Sikeres csere után a többi munkamenet érvénytelen, a cserélő munkamenet megmarad. Feltételezés: az új jelszó legalább 8 karakter.
- K3.8 Az állapotot módosító API kérések **KELL**, hogy `Content-Type: application/json` fejlécet követeljenek meg (CSRF elleni védelem a `SameSite=Strict` mellett).

### K4. HTTPS
- K4.1 A felület **KELL**, hogy csak HTTPS-en legyen elérhető, a konfigban szereplő porton, minden hálózati címen.
- K4.2 Ha saját tanúsítvány és kulcs van megadva, a bridge **KELL**, hogy azt használja. Ha az nem tölthető be, a bridge hibaüzenettel leáll.
- K4.3 Ha nincs saját tanúsítvány, a bridge **KELL**, hogy első indításkor önaláírt tanúsítványt generáljon (`cert.pem`, `key.pem`), és a további indításokon újra azt használja.
  - Feltételezés: a tanúsítvány 10 évig érvényes, és SAN-ként tartalmazza a gép nevét, a `localhost`-ot és a gép IP-címeit.
- K4.4 A port vagy a tanúsítvány módosítása **KELL**, hogy csak újraindítás után lépjen életbe; addig a felület „Újraindítás szükséges” jelzést mutat.

### K5. OBS kapcsolat
- K5.1 A bridge **KELL**, hogy obs-websocket v5 protokollon csatlakozzon a beállított OBS címhez, a megadott jelszóval.
- K5.2 Sikertelen vagy megszakadt kapcsolat után a bridge **KELL**, hogy újrapróbálkozzon. A szünet 2 másodpercről indul, kétszereződik, legfeljebb 30 másodperc, és sikeres csatlakozáskor visszaáll.
- K5.3 Ha az OBS 30-nál régebbi (obs-websocket < 5.3), a bridge **KELL**, hogy ne kezdje el a vezérlést, és a felületen „Nem támogatott OBS verzió” hibát mutasson.
- K5.4 Ha az OBS hitelesítés sikertelen, a felület **KELL**, hogy ezt külön jelezze („Hibás OBS jelszó”).
- K5.5 Ha nincs beállítva OBS cím, a bridge **KELL**, hogy ne próbáljon csatlakozni, és a felület a Beállítások oldalra irányítson.
- K5.6 Az OBS cím vagy jelszó mentése után a bridge **KELL**, hogy a régi kapcsolatot lezárja, és azonnal az új adatokkal csatlakozzon.
- K5.7 Csatlakozáskor a bridge **KELL**, hogy lekérje a teljes állapotot (jelenetek, Stúdió mód, stream, felvétel, audio, a szerkesztett jelenet elemei), utána pedig OBS események alapján frissítse.

### K6. Állapot és élő frissítés
- K6.1 A `GET /api/state` **KELL**, hogy a teljes állapotot adja vissza:
  - OBS kapcsolat: `connected`, hibaok;
  - `studioMode`;
  - jelenetek (UUID, név, sorrend, elrejtett-e);
  - élő és előnézeti jelenet UUID-ja;
  - a szerkesztett jelenet elemei (azonosító, név, láthatóság, csoporttagság);
  - audio források (UUID, név, némítás, hangerő dB-ben, elrejtett-e);
  - stream állapota (aktív, időtartam ms);
  - felvétel állapota (aktív, szüneteltetett, időtartam ms, fájlnév);
  - `restartRequired`.
- K6.2 A `GET /api/events` **KELL**, hogy Server-Sent Events folyam legyen, amely minden állapotváltozáskor a teljes állapotot küldi.
  - Feltételezés: 20 másodpercenként keepalive üzenet megy ki.
- K6.3 Az OBS-ben vagy bármely eszközön végzett változás **KELL**, hogy legfeljebb 1 másodpercen belül megjelenjen minden nyitott felületen.
- K6.4 Az időtartamot a felület **KELL**, hogy helyben léptesse aktív és nem szüneteltetett állapotban. A bridge **AJÁNLOTT**, hogy aktív kimenet esetén 10 másodpercenként lekérje az OBS-től és szinkronizálja.
- K6.5 Ha az OBS kapcsolat megszakad, minden nyitott felület **KELL**, hogy piros sávot mutasson, a vezérlők letiltva legyenek, a Beállítások pedig elérhetők maradjanak.
- K6.6 Ha az SSE kapcsolat megszakad, a felület **KELL**, hogy automatikusan újracsatlakozzon. 401-es válasz esetén a belépési oldalra irányít.

### K7. Vezérlés
Általános szabályok:
- Ha nincs OBS kapcsolat, minden vezérlő API **KELL**, hogy 503-at adjon.
- Ha az OBS elutasítja a kérést, a válasz **KELL**, hogy 502 legyen, az OBS hibaüzenetével.
- Hibás vagy hiányzó mező esetén a válasz 400.
- A kérések kifejezett célállapotot adnak meg (pl. `"muted": true`, `"action": "stop"`), nem váltogatnak („toggle”), így két eszköz egyidejű kattintása nem fordítja vissza egymás műveletét.
- A már fennálló állapotot kérő művelet (pl. stop egy nem futó streamnél) **KELL**, hogy 200-at adjon, és ne okozzon hibát.

- K7.1 Jelenetváltás (`POST /api/scene`, `{ "sceneUuid" }`): Stúdió mód nélkül az élő jelenetet, Stúdió módban az előnézeti jelenetet **KELL** beállítania. Ismeretlen UUID esetén a válasz 404.
- K7.2 Átmenet (`POST /api/transition`): **KELL**, hogy az OBS aktuális átmenetével élőbe küldje az előnézeti jelenetet. Stúdió mód nélkül a válasz 409. Az „Átmenet” gomb csak Stúdió módban látszik.
- K7.3 Stream (`POST /api/stream`, `{ "action": "start" | "stop" }`).
- K7.4 Felvétel (`POST /api/record`, `{ "action": "start" | "stop" | "pause" | "resume" }`). A `pause`/`resume` nem aktív felvételnél 409.
- K7.5 A felület **KELL**, hogy a stream és a felvétel leállítása előtt megerősítést kérjen; indításnál, szüneteltetésnél és folytatásnál nem.
- K7.6 Felvétel közben a felület **KELL**, hogy az aktuális fájl nevét mutassa (mappa nélkül), fájlváltáskor a legújabbat; leállítás után az utoljára mentett fájlét, a következő felvétel indításáig.
  - Feltételezés: ha az OBS indításkor nem adja meg a fájl elérési útját, a név a leállításig „—”.
- K7.7 Némítás (`POST /api/input/mute`, `{ "inputUuid", "muted" }`).
- K7.8 Hangerő (`POST /api/input/volume`, `{ "inputUuid", "volumeDb" }`): a −100…0 tartományon kívüli érték 400.
  - Feltételezés: a csúszka −60…0 dB; a legalsó állás −100 dB-t (gyakorlatilag csend) küld, „−∞” felirattal.
  - Feltételezés: a felület húzás közben legfeljebb 10 kérést küld másodpercenként, az elengedéskor pedig a végső értéket.
- K7.9 Elem láthatósága (`POST /api/sceneitem`, `{ "sceneUuid", "groupName"?, "sceneItemId", "enabled" }`): csoport elemeinél a csoport nevét is meg kell adni.
  - A felület a szerkesztett jelenet legfelső szintű elemeit és a csoportok elemeit (behúzva) **KELL**, hogy mutassa; beágyazott jeleneteket nem bont ki.
  - Ha a szerkesztett jelenet megváltozik, az elemlista **KELL**, hogy frissüljön.
- K7.10 Az elrejtett jelenetek és audio források **NEM** jelenhetnek meg a vezérlő oldalon. Ha az élő jelenet el van rejtve, a felület **KELL**, hogy ennek ellenére kiírja a nevét az állapotsávban.

### K8. Beállítások oldal
- K8.1 A `GET /api/settings` **KELL**, hogy visszaadja a portot, a tanúsítvány útvonalait, az OBS címet és az elrejtési listákat. Az OBS jelszót **NEM** adhatja vissza, csak azt, hogy be van-e állítva.
- K8.2 A `PUT /api/settings` **KELL**, hogy validáljon és mentsen:
  - a port 1–65535 közötti szám;
  - az OBS cím `host:port` formátumú;
  - üresen hagyott OBS jelszó mező nem módosítja a tárolt jelszót.
- K8.3 A jelszócsere külön végponton történik (`POST /api/settings/password`), a K3.7 szerint.
- K8.4 Az elrejtéshez a Beállítások oldal **KELL**, hogy az OBS összes jelenetét és audio forrását jelölőnégyzetekkel listázza. Nem létező UUID **LEHET**, hogy a listában maradjon, de nem okozhat hibát.
- K8.5 Port módosításakor a felület **KELL**, hogy figyelmeztessen: a tűzfalszabály frissítéséhez az `obs_bridge install` parancsot újra le kell futtatni.

### K9. Felület
- K9.1 A felület **KELL**, hogy magyar nyelvű, sötét témájú és 360 px szélességű képernyőn vízszintes görgetés nélkül használható legyen.
- K9.2 A vezérlő oldal felülről lefelé: kapcsolatjelző és élő jelenet neve, stream és felvétel, jelenetek, elemek, audio. Legalább 1024 px szélességen **AJÁNLOTT** több oszlopban megjelennie.
- K9.3 Az élő jelenet gombja és (Stúdió módban) az előnézeti jelenet gombja **KELL**, hogy egymástól és a többitől eltérő kiemelést kapjon.
- K9.4 Vezérlő művelet hibája esetén a felület **KELL**, hogy rövid, magyar nyelvű hibaüzenetet mutasson, és a vezérlő a bridge által küldött valós állapotot jelenítse meg.

## Döntések

### Termékdöntések

| # | Döntés | Indoklás | Elvetett alternatívák |
|---|---|---|---|
| D1 | Egy, másik gépen futó OBS-t vezérel | A tényleges felállás; több OBS átírná az állapotkezelést és a felületet | ugyanazon a gépen futó OBS; több OBS példány |
| D2 | 1–3 felhasználó, közös jelszóval, mindenki mindent vezérelhet | Kis csapat, nincs szükség fiókokra | felhasználók jogosultsági szintekkel |
| D3 | Csak helyi háló, HTTPS | A jelszó és a cookie ne menjen titkosítatlanul | helyi háló HTTP-n; internetes elérés |
| D4 | Kézi futtatás és Windows szolgáltatás is | Mindkét használati mód kell | csak az egyik; tálca ikon |
| D6 | Minden beállítás a felületen | Szolgáltatásként nincs konzol, és nem kell fájlt szerkeszteni | konfigfájl kapcsolókkal; csak kapcsolók |
| D8 | Az első jelszót a program generálja és a naplóba írja | A hálón senki nem előzheti meg a tulajdonost | beállító oldal az első látogatónak; parancssori jelszóbeállítás |
| D17 | 30 napos munkamenet, újraindítás után is megmarad | Telefonon kényelmes | 7 nap memóriában; böngésző bezárásáig |
| D18 | Nincs találgatás elleni védelem | Csak helyi háló, és a bcrypt lassít | IP-nkénti lassítás |
| D19 | Jelszócserekor a többi munkamenet megszűnik | A régi jelszót ismerők azonnal kizárulnak | mindenki bent marad |
| D20 | A felület követi a Stúdió módot, de nem kapcsolja | Ellenőrzött váltás, egyszerű felület | csak közvetlen váltás; kapcsolható Stúdió mód |
| D21 | Az átmenetet az OBS határozza meg | Egyszerűbb felület | átmenet és időtartam választása |
| D22 | Elemek: a szerkesztett jelenet, csoportokkal | A gyakori eset, áttekinthető | bármely jelenet; csak a legfelső szint |
| D23, D27 | Minden jelenet és audio forrás látszik, a beállításokban elrejthetők; hangerő dB-ben | Igazodik az OBS-hez; a segédelemek elrejthetők | szűrés nélkül; csak a jelenet audio forrásai; százalékos csúszka |
| D24 | Minimum OBS 30 | Állandó UUID-k, átnevezéskor nem vesznek el az elrejtések | OBS 28+, név alapján |
| D25 | Megerősítés csak leállításkor | Véletlen leállítás ellen véd, az indítást nem lassítja | mindkét irányban; soha |
| D26, D28 | Felvétel szüneteltetése, időtartam, fájlnév (felvétel közben is, mappa nélkül) | Felhasználói igény | visszajátszási puffer; virtuális kamera; teljes útvonal; csak leállítás után |
| D29 | Nincs VU méter az első verzióban | Sok forgalom és kód; később hozzáadható | VU méter |
| D30, D31 | Egy vezérlő oldal és külön Beállítások oldal, sötét téma | Egy pillantással minden látszik; nem vakít | fülek; rendszer szerinti vagy világos téma |
| D33 | Az OBS kapcsolatot folyamatosan újrapróbálja | Felügyelet nélkül is helyreáll | csatlakozás csak gombra |

### Megvalósítási döntések

| # | Döntés | Indoklás | Elvetett alternatívák |
|---|---|---|---|
| I1 | Go 1.23, `github.com/andreykaipov/goobs` OBS kliens | Érett, típusos obs-websocket v5 kliens | saját protokoll-implementáció |
| I2 | REST parancsok és SSE a teljes állapottal | Az SSE a standard könyvtárral megoldható; a teljes állapot egyszerű klienst ad | WebSocket a böngésző felé; állapotváltozások (diffek) küldése |
| I3 | Vanilla HTML/JS/CSS `embed.FS`-ben | Nincs build lépés, egyetlen exe | frontend keretrendszer |
| D5 | Önaláírt tanúsítvány automatikusan, vagy saját fájl | Működik nyilvános domain nélkül; mkcert is használható | csak saját fájl; csak automatikus |
| D6 | JSON konfig, `version` mezővel | Standard könyvtár; a verzió lehetővé teszi a migrációt | TOML; YAML |
| D7 | Beépített szolgáltatásparancsok (`golang.org/x/sys/windows/svc`) | Nincs szükség külső eszközre | NSSM |
| D9, D14 | Az adatok az exe mellett vannak; nem írható mappánál leállás | Hordozható; mindig egyértelmű, hol vannak az adatok | ProgramData; visszaesés a ProgramData-ra |
| D10, D12 | Felületi jelszó bcrypt-tel, OBS jelszó gépszintű DPAPI-val | A kézi futtatás és a szolgáltatás más fiókkal fut, de ugyanazt a konfigot olvassa | sima szöveg; felhasználói szintű DPAPI |
| D11 | Az OBS beállítás azonnal, a port és a tanúsítvány újraindításkor lép életbe | A futó szerver portja nem cserélhető zavartalanul | minden azonnal, önújraindítással |
| D13 | LocalService fiók | Hálózati programként minimális jog | LocalSystem |
| D15 | Forgatott naplófájl és konzol | Felügyelet nélküli futáshoz kell a fájl | Windows eseménynapló; napló a felületen |
| D16 | Zároló fájl, egy példány mappánként | Két példány felülírná egymás konfigját | nincs védelem |
| D32, D34 | 8443-as port minden címen; késleltetett automatikus indítás | Nem ütközik más webszerverrel; nem lassítja a gép indulását | 443-as port; kézi indítás |
| D35 | Hamis obs-websocket szerver a tesztekben | Valódi OBS nélkül is tesztelhető az újracsatlakozás és az események kezelése | csak kézi próba |
| I4 | Célállapotot adó API (nincs toggle) | Párhuzamos felhasználóknál nem fordítják vissza egymás műveletét | toggle végpontok |
| I5 | A munkamenet-tokenek csak SHA-256 hash-ként tárolódnak | A `sessions.json` ellopásával nem lehet belépni | sima tokenek |

## Tesztelés

A tesztek a bridge nyilvános interfészein keresztül futnak: HTTP API, SSE, parancssor és a fájlok az adatmappában. Az OBS helyén egy hamis obs-websocket v5 szerver áll (D35).

- **Indítás:**
  - üres adatmappánál létrejön a `config.json`, a `cert.pem`, a `key.pem`, a generált jelszó pedig a naplóban van;
  - hibás `config.json`-nál a program leáll, és a fájl változatlan;
  - nem írható mappánál leáll;
  - második példány leáll, és nem módosít fájlt.
- **Hitelesítés:**
  - munkamenet nélkül az API 401-et ad, az oldalak átirányítanak;
  - helyes jelszóval létrejön a cookie, a megfelelő attribútumokkal;
  - rossz jelszónál nincs cookie;
  - a munkamenet a bridge újraindítása után is érvényes, 30 nap inaktivitás után nem (szimulált órával);
  - jelszócsere után a többi munkamenet 401-et kap, a cserélő nem;
  - a `sessions.json` nem tartalmazza a nyers tokent;
  - `Content-Type: application/json` nélküli POST elutasítva.
- **OBS kapcsolat:**
  - a hamis szerver leállításakor az állapot `connected:false`, a vezérlő API-k 503-at adnak;
  - újraindítása után 30 másodpercen belül helyreáll a kapcsolat;
  - hibás OBS jelszónál és túl régi verziónál a megfelelő hibaok jelenik meg;
  - az OBS cím mentése után a bridge az új címhez csatlakozik.
- **Állapot és SSE:** a hamis szerver eseményei (jelenetváltás, Stúdió mód, stream, felvétel indítása/szüneteltetése/leállítása fájlnévvel, némítás, hangerő, elem láthatósága) 1 másodpercen belül megjelennek az SSE folyamban és a `GET /api/state`-ben.
- **Vezérlés:**
  - minden végpont a megfelelő obs-websocket kérést küldi a hamis szervernek;
  - Stúdió módban a jelenetváltás az előnézeti jelenetet állítja;
  - Stúdió mód nélkül az átmenet 409;
  - ismételt stop vagy némítás 200, és nem okoz hibát;
  - érvénytelen mező 400, ismeretlen UUID 404, OBS hiba 502.
- **Beállítások:**
  - a GET nem adja vissza az OBS jelszót;
  - üres OBS jelszó mező nem módosítja a tárolt jelszót;
  - a DPAPI-titkosított jelszó a mentés után visszafejthető;
  - másik gépről származó (nem visszafejthető) jelszónál a megfelelő hibajelzés jelenik meg;
  - a port módosítása `restartRequired: true`;
  - az elrejtett UUID-k kimaradnak a vezérlő nézetből, de az állapotban `hidden: true`-val szerepelnek.
- **Szolgáltatás (kézi, rendszergazdaként):** az `install` / `start` / `stop` / `uninstall` működik, a szolgáltatás LocalService fiókkal, késleltetett automatikus indítással fut, és a tűzfalszabály létrejön, majd törlődik.
- **Végső próba valódi OBS 30+-szal:** az 1–12. felhasználói történet végigjátszása telefonon és asztali böngészőben.

## Nyitott kérdések

1. **Mit tegyen az üzemeltető, ha elfelejti a felületi jelszót?** Javaslat: egy `obs_bridge reset-password` parancs, amely új jelszót generál, a naplóba és a konzolra írja, és minden munkamenetet érvénytelenít.
2. **A munkamenetek sikeres belépéskor vagy jelszócserekor kerüljenek-e be a naplóba?** Javaslat: igen, IP-címmel, token nélkül.
3. **Kell-e a Beállítások oldalon „Újraindítás” gomb a port vagy a tanúsítvány változása után?** Javaslat: nem az első verzióban; a felület kiírja, hogy a programot vagy a szolgáltatást újra kell indítani.
4. **Hogyan jelenjenek meg a sok jelenetet (20+) tartalmazó listák telefonon?** Javaslat: két oszlopos gombrács, görgethető; szűrő nem kell.
5. **Kell-e verziószám és frissítési ellenőrzés?** Javaslat: a verzió (`obs_bridge.exe --version` és a felület lábléce) igen, frissítési ellenőrzés nem.
