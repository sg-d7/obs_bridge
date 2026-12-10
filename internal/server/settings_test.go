package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"obs_bridge/internal/auth"
	"obs_bridge/internal/config"
	"obs_bridge/internal/obs"
	"obs_bridge/internal/obs/obstest"
	"obs_bridge/internal/secret"
)

type liveState struct {
	Connected bool   `json:"connected"`
	Error     string `json:"error"`
	ErrorCode string `json:"errorCode"`
}

// setupSettings a megadott konfiggal (a main-hez hasonlóan) indít egy futó OBS
// klienst és egy bejelentkezett tesztszervert. A konfigot az adatmappába is menti.
func setupSettings(t *testing.T, cfg config.Config) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	cfg.UI.PasswordBcrypt = testHash
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}

	client := obs.NewWithTarget(OBSTarget(cfg))
	client.MinBackoff = 20 * time.Millisecond
	client.MaxBackoff = 100 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { client.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	sessions, err := auth.LoadSessions(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewTLSServer(New(Options{
		OBS: client, Static: testStatic, Sessions: sessions, DataDir: dir, Config: cfg,
	}))
	t.Cleanup(ts.Close)
	setupClient(ts)
	login(t, ts, testPassword)
	return ts, dir
}

func waitLive(t *testing.T, ts *httptest.Server, what string, ok func(liveState) bool) liveState {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		resp, err := ts.Client().Get(ts.URL + "/api/state")
		if err != nil {
			t.Fatal(err)
		}
		var s liveState
		json.NewDecoder(resp.Body).Decode(&s)
		resp.Body.Close()
		if ok(s) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("nem állt be: %s; utolsó állapot: %+v", what, s)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func putSettings(t *testing.T, ts *httptest.Server, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/settings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return resp, b.String()
}

func cfgWith(address, password string, t *testing.T) config.Config {
	t.Helper()
	cfg := config.Default()
	cfg.OBS.Address = address
	if password != "" {
		enc, err := secret.Encrypt(password)
		if err != nil {
			t.Fatal(err)
		}
		cfg.OBS.PasswordDPAPI = enc
	}
	return cfg
}

func TestSettingsGetHidesPassword(t *testing.T) {
	ts, _ := setupSettings(t, cfgWith("127.0.0.1:1", "nagyon-titkos", t))

	resp, err := ts.Client().Get(ts.URL + "/api/settings")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var raw map[string]any
	json.NewDecoder(resp.Body).Decode(&raw)
	if raw["obsAddress"] != "127.0.0.1:1" || raw["obsPasswordSet"] != true {
		t.Fatalf("válasz: %v", raw)
	}
	for k, v := range raw {
		if s, ok := v.(string); ok && strings.Contains(s, "nagyon-titkos") {
			t.Fatalf("a %s mező tartalmazza a jelszót", k)
		}
	}
	for _, k := range []string{"obsPassword", "passwordDpapi", "passwordBcrypt"} {
		if _, ok := raw[k]; ok {
			t.Fatalf("a válaszban szerepel a(z) %s mező: %v", k, raw)
		}
	}
}

func TestSettingsSaveEncryptsAndReconnects(t *testing.T) {
	ts, dir := setupSettings(t, cfgWith("127.0.0.1:1", "", t))

	fake := obstest.New(t)
	fake.SetPassword("obs-jelszo")
	resp, body := putSettings(t, ts, `{"obsAddress":"`+fake.Addr()+`","obsPassword":"obs-jelszo"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT: %d %s", resp.StatusCode, body)
	}
	waitLive(t, ts, "csatlakozás az új címhez", func(s liveState) bool { return s.Connected })

	saved, _, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.OBS.Address != fake.Addr() {
		t.Fatalf("mentett cím: %q", saved.OBS.Address)
	}
	if strings.Contains(saved.OBS.PasswordDPAPI, "obs-jelszo") {
		t.Fatal("a jelszó titkosítatlanul került a konfigba")
	}
	if pw, err := secret.Decrypt(saved.OBS.PasswordDPAPI); err != nil || pw != "obs-jelszo" {
		t.Fatalf("visszafejtve: %q, %v", pw, err)
	}
}

func TestSettingsEmptyPasswordKeepsStored(t *testing.T) {
	ts, dir := setupSettings(t, cfgWith("127.0.0.1:1", "regi-jelszo", t))
	before, _, _ := config.Load(dir)

	resp, body := putSettings(t, ts, `{"obsAddress":"127.0.0.1:2","obsPassword":""}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT: %d %s", resp.StatusCode, body)
	}
	after, _, _ := config.Load(dir)
	if after.OBS.PasswordDPAPI != before.OBS.PasswordDPAPI {
		t.Fatal("az üres jelszómező megváltoztatta a tárolt jelszót")
	}
	if after.OBS.Address != "127.0.0.1:2" {
		t.Fatalf("mentett cím: %q", after.OBS.Address)
	}
}

func TestSettingsInvalidAddress(t *testing.T) {
	ts, dir := setupSettings(t, cfgWith("127.0.0.1:1", "", t))

	for _, addr := range []string{"abc", "", ":4455", "host:0", "host:70000", "host:port", "a b:4455"} {
		resp, body := putSettings(t, ts, `{"obsAddress":"`+addr+`"}`)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%q → %d %s", addr, resp.StatusCode, body)
		}
	}
	if saved, _, _ := config.Load(dir); saved.OBS.Address != "127.0.0.1:1" {
		t.Fatalf("hibás kérés után megváltozott a cím: %q", saved.OBS.Address)
	}
}

func TestSettingsWrongOBSPassword(t *testing.T) {
	fake := obstest.New(t)
	fake.SetPassword("helyes")
	ts, _ := setupSettings(t, cfgWith(fake.Addr(), "rossz", t))

	s := waitLive(t, ts, "auth_failed", func(s liveState) bool { return s.ErrorCode == "auth_failed" })
	if s.Error != "Hibás OBS jelszó." {
		t.Fatalf("hibaüzenet: %q", s.Error)
	}
}

func TestSettingsUnsupportedOBSVersion(t *testing.T) {
	fake := obstest.New(t)
	fake.SetWebSocketVersion("5.2.0")
	ts, _ := setupSettings(t, cfgWith(fake.Addr(), "", t))

	s := waitLive(t, ts, "unsupported_version", func(s liveState) bool { return s.ErrorCode == "unsupported_version" })
	if !strings.Contains(s.Error, "Nem támogatott OBS verzió") {
		t.Fatalf("hibaüzenet: %q", s.Error)
	}
}

func TestSettingsNoAddressNoAttempt(t *testing.T) {
	ts, _ := setupSettings(t, cfgWith("", "", t))

	s := waitLive(t, ts, "not_configured", func(s liveState) bool { return s.ErrorCode == "not_configured" })
	if s.Connected {
		t.Fatal("cím nélkül kapcsolódva")
	}
}

func TestSettingsUndecryptablePasswordNoAttempt(t *testing.T) {
	fake := obstest.New(t)
	cfg := cfgWith(fake.Addr(), "", t)
	// Másik gépről másolt (itt nem visszafejthető) titok.
	cfg.OBS.PasswordDPAPI = base64.StdEncoding.EncodeToString([]byte("idegen gép DPAPI blobja"))
	ts, _ := setupSettings(t, cfg)

	waitLive(t, ts, "password_undecryptable", func(s liveState) bool { return s.ErrorCode == "password_undecryptable" })
	time.Sleep(100 * time.Millisecond)
	if n := fake.ConnectionAttempts(); n != 0 {
		t.Fatalf("%d csatlakozási kísérlet nem visszafejthető jelszóval", n)
	}

	// Az új jelszó megadása után csatlakozik.
	resp, body := putSettings(t, ts, `{"obsAddress":"`+fake.Addr()+`","obsPassword":"uj"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT: %d %s", resp.StatusCode, body)
	}
	waitLive(t, ts, "csatlakozás az új jelszóval", func(s liveState) bool { return s.Connected })
}

func TestSettingsRequireSession(t *testing.T) {
	ts := newTestServer(t, obs.New(""), t.TempDir())
	if resp := statusOf(t, ts, "/api/settings"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /api/settings munkamenet nélkül: %d", resp.StatusCode)
	}
	if resp, _ := putSettings(t, ts, `{"obsAddress":"127.0.0.1:1"}`); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("PUT /api/settings munkamenet nélkül: %d", resp.StatusCode)
	}
	if resp := statusOf(t, ts, "/beallitasok"); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("GET /beallitasok munkamenet nélkül: %d", resp.StatusCode)
	}
}
