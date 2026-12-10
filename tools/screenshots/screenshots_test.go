//go:build screenshots

package screenshots

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"obs_bridge/internal/auth"
	"obs_bridge/internal/config"
	"obs_bridge/internal/obs"
	"obs_bridge/internal/obs/obstest"
	"obs_bridge/internal/server"
	"obs_bridge/web"
)

// outDir a képek helye a modul gyökeréhez képest.
const outDir = "../../docs/images"

// demoOBS egy élethű műsort állít össze a hamis OBS-ben.
func demoOBS(t *testing.T) *obstest.Server {
	fake := obstest.New(t)
	fake.SetScenes(
		obstest.Scene{UUID: "uuid-kamera", Name: "Kamera"},
		obstest.Scene{UUID: "uuid-prezentacio", Name: "Prezentáció"},
		obstest.Scene{UUID: "uuid-interju", Name: "Interjú"},
		obstest.Scene{UUID: "uuid-szunet", Name: "Szünet"},
		obstest.Scene{UUID: "uuid-vege", Name: "Vége"},
		obstest.Scene{UUID: "uuid-seged", Name: "Segéd: feliratok"},
	)
	fake.SetSceneItems("uuid-kamera",
		obstest.Item{ID: 1, Name: "Logó", Enabled: true},
		obstest.Item{ID: 2, Name: "Alsó harmad", Enabled: true, Children: []obstest.Item{
			{ID: 1, Name: "Előadó neve", Enabled: true},
			{ID: 2, Name: "Előadás címe", Enabled: false},
		}},
		obstest.Item{ID: 3, Name: "Webkamera", Enabled: true},
		obstest.Item{ID: 4, Name: "Háttér", Enabled: true},
	)
	fake.SetSceneItems("uuid-prezentacio",
		obstest.Item{ID: 1, Name: "Webkamera (kicsi)", Enabled: true},
		obstest.Item{ID: 2, Name: "Diák (ablakrögzítés)", Enabled: true},
		obstest.Item{ID: 3, Name: "Háttér", Enabled: true},
	)
	fake.SetInputs(
		obstest.Input{UUID: "uuid-mikrofon", Name: "Mikrofon", HasAudio: true, VolumeDb: -6},
		obstest.Input{UUID: "uuid-asztal", Name: "Asztali hang", HasAudio: true, VolumeDb: -15, Muted: true},
		obstest.Input{UUID: "uuid-zene", Name: "Háttérzene", HasAudio: true, VolumeDb: -28},
		obstest.Input{UUID: "uuid-logo", Name: "Logó", HasAudio: false},
	)
	return fake
}

func TestScreenshots(t *testing.T) {
	must(t, os.MkdirAll(outDir, 0o755), "a képmappa")
	fake := demoOBS(t)

	// A bridge a main.go-hoz hasonlóan, de ideiglenes adatmappával.
	dir := t.TempDir()
	hash, err := auth.HashPassword("demo-jelszo")
	must(t, err, "jelszó")
	cfg := config.Default()
	cfg.OBS.Address = fake.Addr()
	cfg.UI.PasswordBcrypt = hash
	cfg.UI.HiddenScenes = []string{"uuid-seged"}
	must(t, config.Save(dir, cfg), "konfig")

	client := obs.NewWithTarget(server.OBSTarget(cfg))
	client.SyncInterval = 200 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { client.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	sessions, err := auth.LoadSessions(dir, nil)
	must(t, err, "munkamenetek")
	ts := httptest.NewTLSServer(server.New(server.Options{
		OBS: client, Static: web.Static(), Sessions: sessions, DataDir: dir, Config: cfg,
	}))
	t.Cleanup(ts.Close)
	token, err := sessions.Create()
	must(t, err, "munkamenet")

	// API hívás a böngészőn kívülről (a beállítások és a jelenetváltás előkészítéséhez).
	api := func(method, path, body string) {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: server.CookieName, Value: token})
		resp, err := ts.Client().Do(req)
		must(t, err, path)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s %s: %d", method, path, resp.StatusCode)
		}
	}

	// Várjuk a kapcsolatot, majd elindítjuk a streamet és a felvételt.
	for !client.State().Connected {
		time.Sleep(50 * time.Millisecond)
	}
	fake.StartOutput("stream")
	fake.SetRecordPath(`D:\Felvételek\2026-12-10 19-30-05.mkv`)
	fake.StartOutput("record")
	fake.SetOutputDuration("stream", (1*3600+23*60+45)*1000)
	fake.SetOutputDuration("record", (42*60+10)*1000)
	time.Sleep(500 * time.Millisecond) // a kliens szinkronizálja az időtartamot

	b := startBrowser(t)
	img := func(name string) string { return filepath.Join(outDir, name) }
	controlReady := `document.querySelectorAll('#scenes button').length > 0 &&
		document.querySelectorAll('#inputs .input-row').length > 0 &&
		document.querySelector('#stream').classList.contains('active')`

	// 1. Belépési oldal (még süti nélkül).
	b.setViewport(phone, phone.height)
	b.navigate(ts.URL + "/login")
	b.waitFor("belépési oldal", `document.getElementById('password') !== null`)
	b.shot(img("belepes.png"), phone, false)

	// 2. Vezérlő oldal telefonon és asztali gépen.
	b.setCookie(ts.URL, server.CookieName, token)
	b.navigate(ts.URL + "/")
	b.waitFor("vezérlő oldal", controlReady)
	b.shot(img("vezerlo-telefon.png"), phone, true)

	b.setViewport(desktop, desktop.height)
	b.navigate(ts.URL + "/")
	b.waitFor("vezérlő oldal (asztali)", controlReady)
	b.shot(img("vezerlo-asztali.png"), desktop, true)

	// 3. Stúdió mód: az előnézet a Prezentáció.
	b.setViewport(phone, phone.height)
	b.navigate(ts.URL + "/")
	b.waitFor("vezérlő oldal", controlReady)
	fake.SetStudioMode(true)
	b.waitFor("Stúdió mód", `!document.getElementById('transition').hidden`)
	api("POST", "/api/scene", `{"sceneUuid":"uuid-prezentacio"}`)
	b.waitFor("előnézet", `document.querySelector('#scenes button.preview') !== null &&
		document.getElementById('items-scene').textContent.includes('Prezentáció')`)
	b.shot(img("studio-mod.png"), phone, true)
	fake.SetStudioMode(false)

	// 4. Beállítások: elrejtett segédjelenet, mentett, de még nem érvényes port.
	api("PUT", "/api/settings", `{"port":9443}`)
	b.navigate(ts.URL + "/beallitasok")
	b.waitFor("beállítások", `document.querySelectorAll('#hidden-scenes input').length > 0 &&
		!document.getElementById('restart').hidden`)
	showDemoAddress(b, fake.Addr())
	b.shot(img("beallitasok.png"), phone, true)
	api("PUT", "/api/settings", `{"port":8443}`)

	// 5. Megszakadt OBS kapcsolat.
	b.navigate(ts.URL + "/")
	b.waitFor("vezérlő oldal", controlReady)
	fake.Stop()
	b.waitFor("piros sáv", `!document.getElementById('banner').hidden`)
	showDemoAddress(b, fake.Addr())
	b.shot(img("nincs-kapcsolat.png"), phone, false)
}

// demoAddress a képeken látható OBS cím. A hamis OBS véletlen helyi porton fut;
// a képen egy szokásos hálózati cím szemlélteti a valós használatot.
const demoAddress = "192.168.1.10:4455"

// showDemoAddress a lapon megjelenő OBS címet (beviteli mező, hibasáv) a
// szemléltető címre cseréli. Csak a megjelenítést érinti.
func showDemoAddress(b *browser, real string) {
	b.eval(`(() => {
		const real = ` + strconv.Quote(real) + `, demo = ` + strconv.Quote(demoAddress) + `;
		const input = document.getElementById('obs-address');
		if (input) input.value = demo;
		const banner = document.getElementById('banner');
		if (banner) banner.textContent = banner.textContent.replace(real, demo);
		return true;
	})()`)
}
