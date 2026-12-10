package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"obs_bridge/internal/auth"
	"obs_bridge/internal/config"
	"obs_bridge/internal/obs"
	"obs_bridge/internal/obs/obstest"
)

// startHidden a dir mappa konfigjával indít egy, a hamis OBS-hez kapcsolódó,
// bejelentkezett szervert (egy „indítást” utánoz).
func startHidden(t *testing.T, fake *obstest.Server, dir string) *httptest.Server {
	t.Helper()
	cfg, _, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	client := obs.New(fake.Addr())
	client.MinBackoff = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { client.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	sessions, err := auth.LoadSessions(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewTLSServer(New(Options{OBS: client, Static: testStatic, Sessions: sessions, DataDir: dir, Config: cfg}))
	t.Cleanup(ts.Close)
	setupClient(ts)
	login(t, ts, testPassword)
	waitState(t, ts, 2*time.Second, func(s stateBody) bool { return s.Connected && len(s.Scenes) > 0 })
	return ts
}

func hiddenFake(t *testing.T) (*obstest.Server, string) {
	fake := obstest.New(t)
	fake.SetScenes(
		obstest.Scene{UUID: "uuid-kamera", Name: "Kamera"},
		obstest.Scene{UUID: "uuid-seged", Name: "Segéd"},
	)
	withInputs(fake)
	dir := t.TempDir()
	cfg := config.Default()
	cfg.UI.PasswordBcrypt = testHash
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	return fake, dir
}

func sceneHidden(s stateBody, uuid string) (hidden, found bool) {
	for _, sc := range s.Scenes {
		if sc.UUID == uuid {
			return sc.Hidden, true
		}
	}
	return false, false
}

func TestHiddenSceneAndInputPersist(t *testing.T) {
	fake, dir := hiddenFake(t)
	ts := startHidden(t, fake, dir)

	resp, body := putSettings(t, ts, `{"hiddenScenes":["uuid-seged","nincs-ilyen"],"hiddenInputs":["uuid-asztal"]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mentés: %d %s", resp.StatusCode, body)
	}
	check := func(ts *httptest.Server, when string) {
		s := getState(t, ts)
		if h, ok := sceneHidden(s, "uuid-seged"); !ok || !h {
			t.Fatalf("%s: a Segéd jelenet nem rejtett: %+v", when, s.Scenes)
		}
		if h, _ := sceneHidden(s, "uuid-kamera"); h {
			t.Fatalf("%s: a Kamera jelenet rejtett", when)
		}
		if in := findInput(s, "uuid-asztal"); in == nil || !in.Hidden {
			t.Fatalf("%s: az asztali hang nem rejtett: %+v", when, s.Inputs)
		}
		if in := findInput(s, "uuid-mikrofon"); in == nil || in.Hidden {
			t.Fatalf("%s: a mikrofon rejtett: %+v", when, s.Inputs)
		}
	}
	check(ts, "mentés után")

	// „Újraindítás”: új szerver ugyanabból a mappából.
	check(startHidden(t, fake, dir), "újraindítás után")
}

func TestHiddenSurvivesRename(t *testing.T) {
	fake, dir := hiddenFake(t)
	ts := startHidden(t, fake, dir)
	if resp, body := putSettings(t, ts, `{"hiddenScenes":["uuid-seged"],"hiddenInputs":["uuid-mikrofon"]}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("mentés: %d %s", resp.StatusCode, body)
	}

	fake.RenameScene("uuid-seged", "Segéd (új)")
	fake.Emit("InputNameChanged", map[string]any{"inputUuid": "uuid-mikrofon", "inputName": "Mikrofon 2", "oldInputName": "Mikrofon"})
	s := waitState(t, ts, time.Second, func(s stateBody) bool {
		in := findInput(s, "uuid-mikrofon")
		for _, sc := range s.Scenes {
			if sc.UUID == "uuid-seged" && sc.Name == "Segéd (új)" {
				return in != nil && in.Name == "Mikrofon 2"
			}
		}
		return false
	})
	if h, _ := sceneHidden(s, "uuid-seged"); !h {
		t.Fatal("átnevezés után a jelenet már nem rejtett")
	}
	if !findInput(s, "uuid-mikrofon").Hidden {
		t.Fatal("átnevezés után az audio forrás már nem rejtett")
	}
}

func TestHiddenUnknownUUIDIsHarmless(t *testing.T) {
	fake, dir := hiddenFake(t)
	cfg, _, _ := config.Load(dir)
	cfg.UI.HiddenScenes = []string{"torolt-jelenet"}
	cfg.UI.HiddenInputs = []string{"torolt-forras"}
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	ts := startHidden(t, fake, dir)
	s := getState(t, ts)
	for _, sc := range s.Scenes {
		if sc.Hidden {
			t.Fatalf("rejtett jelenet: %+v", sc)
		}
	}
	if resp, body := postJSON(t, ts, "/api/scene", `{"sceneUuid":"uuid-seged"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("jelenetváltás: %d %s", resp.StatusCode, body)
	}
}
