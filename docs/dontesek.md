# Döntések és fogalmak

A tervezési egyeztetés során rögzített megállapodások. Ez nem specifikáció, hanem a döntések naplója.

## Fogalmak

- **Munkamenet:** egy eszköz (böngésző) bejelentkezett állapota a webfelületen. Sikeres belépéskor jön létre, és egy cookie-ban tárolt véletlen token azonosítja. Nem azonos az OBS-hez fűződő kapcsolattal.
- **Élő jelenet:** az OBS „Program” jelenete, ami éppen adásban/felvételben látszik.
- **Előnézeti jelenet:** Stúdió módban az OBS „Preview” jelenete, ami az „Átmenet” gomb megnyomásakor kerül élőbe. Stúdió mód nélkül nincs előnézeti jelenet.
- **Szerkesztett jelenet:** amelynek az elemeit a felület mutatja; Stúdió módban az előnézeti, egyébként az élő jelenet.

## Döntések

### D1. A bridge másik gépen fut, mint az OBS, és egyetlen OBS példányt vezérel
- A bridge a helyi hálón keresztül, obs-websocket v5-ön kapcsolódik egy távoli OBS-hez.
- **Következmény:** a bridge és az OBS közötti kapcsolat nem titkosított (az obs-websocket nem támogat TLS-t), ezért az OBS WebSocket jelszavát mindig be kell állítani.
- **Miért nehéz később változtatni:** ha később több OBS-t kellene vezérelni, az átírná az állapotkezelést, az API-t és a felületet is.

### D2. 1–3 egyidejű felhasználó, közös jelszóval
- Nincsenek külön fiókok és jogosultságok; aki belép, mindent vezérelhet.
- Ütközéskezelés nincs: mindig az utolsó parancs érvényes, az élő frissítés minden kliensen szinkronban tartja a képet.

### D3. Elérés csak a helyi hálóról, HTTPS-en
- **Miért:** a jelszó és a session cookie ne menjen titkosítatlanul a hálózaton.

### D4. Kétféle futtatási mód: kézzel indított exe és Windows szolgáltatás
- Ugyanaz a bináris mindkét módban fut.

### D5. HTTPS tanúsítvány: automatikusan generált önaláírt, vagy saját fájl
- Ha nincs megadva saját cert/key fájl, a program első indításkor generál egy önaláírt tanúsítványt és elmenti.
- Saját tanúsítvány (pl. mkcert) megadható, és akkor azt használja.
- **Következmény:** önaláírt tanúsítványnál a böngésző eszközönként egyszer figyelmeztet.

### D6. A beállítások a webfelületen szerkeszthetők, JSON fájlban tárolva
- Szolgáltatásként nincs konzol, ezért az OBS cím, a jelszavak, a port stb. a felületen állíthatók.
- **Miért JSON:** a Go standard könyvtára kezeli, nincs plusz függőség.
- **Miért nehéz később változtatni:** a fájlformátum és a mezőnevek a meglévő telepítésekben már el lesznek mentve; később csak migrációval módosíthatók.

### D7. Windows szolgáltatás beépített parancsokkal
- `obs_bridge install` / `uninstall` / `start` / `stop` (rendszergazdaként), a `golang.org/x/sys/windows/svc` csomaggal.

### D8. Az első felületi jelszót a program generálja, és kiírja a naplóba
- Első indításkor véletlen jelszó készül, ami a konzolon és a naplófájlban jelenik meg; belépés után a felületen megváltoztatható.
- **Miért:** a helyi hálón senki nem előzheti meg a tulajdonost egy „első látogató állítja be” oldallal.

### D9. A konfig, a tanúsítvány és a napló az exe mellett van
- **Következmény:** a programot írható mappába kell telepíteni (nem a Program Files alá), és a szolgáltatás fiókjának is írnia kell a mappát.

### D10. Jelszótárolás: felületi jelszó bcrypt hash-ként, OBS jelszó DPAPI-val titkosítva
- A felületi jelszó nem visszafejthető. Az OBS jelszót a Windows DPAPI titkosítja, így csak ezen a gépen fejthető vissza; ha a konfigot másik gépre viszik, az OBS jelszót újra meg kell adni.
- **Miért nehéz később változtatni:** a már elmentett konfigok ebben a formában tárolják a jelszavakat; váltáskor migráció kell.

### D11. A beállítások életbe lépése
- Az OBS cím és jelszó mentéskor azonnal érvényes, a bridge újracsatlakozik.
- A port és a tanúsítvány változásához újraindítás kell; ezt a felület jelzi.

### D12. DPAPI gépszintű hatókörrel
- **Miért:** a kézi futtatás és a szolgáltatás más fiókkal fut, de ugyanazt a konfigot kell olvasniuk.
- **Következmény:** ezen a gépen bármely bejelentkezett felhasználó visszafejthetné az OBS jelszót; másik gépen senki.

### D13. A szolgáltatás LocalService fiókkal fut
- Az `install` parancs írási jogot ad neki az exe mappájára (konfig, tanúsítvány, napló).
- **Miért:** hálózatról elérhető programként minél kevesebb joga legyen.

### D14. Nem írható exe mappa esetén a program hibaüzenettel leáll
- Az üzenet megmondja, hogy írható mappába kell áthelyezni (pl. `C:\obs_bridge`). Más helyre nem esik vissza, így mindig egyértelmű, hol vannak az adatok.

### D15. Naplózás fájlba és konzolra, méretkorláttal
- `obs_bridge.log` az exe mellett, kb. 5 MB-onként forgatva, néhány régi példány megmarad. Kézi futtatáskor a konzolra is ír.

### D16. Egyszerre csak egy példány futhat egy mappából
- Zároló fájl az exe mellett; a második példány hibaüzenettel kilép.
- **Miért:** két példány felülírná egymás konfigját.

### D17. A munkamenet 30 napig él, fájlban tárolva
- Használat közben meghosszabbodik, és a program újraindítását is túléli. A tokenek csak hash-ként kerülnek a fájlba.

### D18. Nincs külön védelem a jelszó találgatása ellen
- **Miért:** csak helyi hálóról érhető el, és a bcrypt eleve lassítja a próbálkozásokat.

### D19. Jelszócserekor minden más munkamenet megszűnik
- Csak a jelszót megváltoztató eszköz marad bejelentkezve.

### D20. A felület követi az OBS Stúdió módját
- Bekapcsolt Stúdió módban a jelenetgomb az előnézeti jelenetet állítja, és megjelenik egy „Átmenet” gomb; kikapcsolva a jelenet azonnal élőbe kerül.
- A Stúdió mód a felületről nem kapcsolható.

### D21. Az átmenetet az OBS beállítása határozza meg
- A felület nem választ átmenetet és időtartamot.

### D22. Láthatóság: a szerkesztett jelenet elemei, csoportokkal
- A csoportok elemei behúzva jelennek meg és külön kapcsolhatók; a beágyazott jeleneteket a felület nem bontja ki.

### D23. Minden jelenet megjelenik, a beállításokban elrejthetők
- Az OBS sorrendjében jelennek meg; egyes jelenetek (pl. segédjelenetek) a beállításokban elrejthetők.

### D24. Minimum OBS 30, a konfig UUID alapján azonosít
- Az elrejtett jeleneteket és audio forrásokat a konfig UUID szerint tárolja, így átnevezéskor sem vesznek el a beállítások.
- **Miért nehéz később változtatni:** a konfigban tárolt azonosítók formája; régebbi OBS támogatásához névalapú tárolás és migráció kellene.

### D25. Megerősítés csak a stream és a felvétel leállításakor
- Az indítás azonnal történik; leállítás előtt a felület rákérdez.

### D26. Extra funkciók
- Felvétel szüneteltetése és folytatása.
- Időtartam kijelzése streamnél és felvételnél.
- Felvétel esetén a rögzített fájl nevének kiírása.
- Nem része: visszajátszási puffer, virtuális kamera.

### D27. Minden audio forrás megjelenik, elrejthetők, hangerő dB-ben
- Minden hanggal rendelkező forrás (a globálisak is), a jelenetekhez hasonlóan elrejthető; a csúszka −60…0 dB tartományú, mint az OBS keverője.

### D28. A rögzített fájl neve felvétel közben is látszik, mappa nélkül
- Felvétel alatt az aktuális fájl neve (fájlvágásnál a legfrissebbé), leállítás után az utoljára mentett fájlé.

### D29. Nincs élő hangszintmérő az első verzióban
- **Miért:** az OBS másodpercenként kb. 20 frissítést küld, ami több hálózati forgalom és kód. Később hozzáadható.

### D30. Elrendezés: egy vezérlő oldal és külön Beállítások oldal
- A vezérlő oldalon felül a stream és a felvétel, alatta a jelenetek, az elemek és az audio; széles képernyőn több oszlopban.

### D31. Sötét színséma

### D32. Alapértelmezett port 8443, minden hálózati címen
- A felület `https://<gép-IP>:8443` címen érhető el; a port a beállításokban változtatható (újraindítással, D11).
- Az `install` parancs Windows tűzfalszabályt is felvesz a porthoz.

### D33. Elérhetetlen OBS esetén folyamatos újrapróbálás
- 2 másodperctől növekvő, legfeljebb 30 másodperces szünetekkel próbálkozik.
- A felületen piros sáv jelzi a kapcsolat hiányát; a vezérlők le vannak tiltva, a Beállítások elérhetők.

### D34. A szolgáltatás automatikusan, késleltetve indul
- Leálláskor a Windows újraindítja.

### D35. Tesztelés hamis OBS szerverrel
- A tesztek egy obs-websocket-et utánzó szervert indítanak, így valódi OBS nélkül is ellenőrizhető a csatlakozás, az újracsatlakozás és az események kezelése. A végső próba valódi OBS-sel történik.

### D36. A beállítások mentése részleges, a saját tanúsítványt mentéskor ellenőrzi
- A `PUT /api/settings` csak a kérésben szereplő mezőket módosítja, így a Beállítások oldal űrlapjai külön menthetők.
- Betölthetetlen saját tanúsítványt a bridge nem ment el (400), mert az a következő indítást megakadályozná (K4.2).

### D37. Hibás jelenlegi jelszó jelszócserénél 403
- A rossz jelenlegi jelszó 403-at ad (nem 401-et), hogy a felület ne értelmezze lejárt munkamenetként.
