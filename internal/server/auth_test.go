package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"golang.org/x/crypto/bcrypt"

	"obs_bridge/internal/auth"
	"obs_bridge/internal/config"
	"obs_bridge/internal/obs"
)

const testPassword = "titkos-jelszo-123"

var testStatic = fstest.MapFS{
	"index.html":    {Data: []byte("<!DOCTYPE html><title>OBS Bridge</title>")},
	"login.html":    {Data: []byte("<!DOCTYPE html><title>Belépés</title>")},
	"login.js":      {Data: []byte("// belépés")},
	"settings.html": {Data: []byte("<!DOCTYPE html><title>Beállítások</title>")},
	"style.css":     {Data: []byte("body{}")},
}

// testHash a tesztjelszó hash-e; a gyors tesztekért a legkisebb költséggel.
var testHash = func() string {
	h, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		panic(err)
	}
	return string(h)
}()

// newTestServer a megadott adatmappából betöltött munkamenetekkel indít egy
// tesztszervert. A kliens sütitárolót használ, és nem követi az átirányításokat.
func newTestServer(t *testing.T, client *obs.Client, dir string) *httptest.Server {
	t.Helper()
	return newTestServerWithClock(t, client, dir, nil)
}

func newTestServerWithClock(t *testing.T, client *obs.Client, dir string, now func() time.Time) *httptest.Server {
	t.Helper()
	sessions, err := auth.LoadSessions(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.UI.PasswordBcrypt = testHash
	cfg.OBS.Address = ""
	ts := httptest.NewTLSServer(New(Options{
		OBS: client, Static: testStatic, Sessions: sessions, DataDir: dir, Config: cfg,
	}))
	t.Cleanup(ts.Close)
	setupClient(ts)
	return ts
}

// setupClient sütitárolót ad a tesztkliensnek, és kikapcsolja az átirányítások követését.
func setupClient(ts *httptest.Server) {
	jar, _ := cookiejar.New(nil)
	ts.Client().Jar = jar
	ts.Client().CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
}

func postJSON(t *testing.T, ts *httptest.Server, path, body string) (*http.Response, string) {
	t.Helper()
	resp, err := ts.Client().Post(ts.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func login(t *testing.T, ts *httptest.Server, password string) *http.Response {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"password": password})
	resp, got := postJSON(t, ts, "/login", string(body))
	if password == testPassword && resp.StatusCode != http.StatusOK {
		t.Fatalf("belépés: %d %s", resp.StatusCode, got)
	}
	return resp
}

func statusOf(t *testing.T, ts *httptest.Server, path string) *http.Response {
	t.Helper()
	resp, err := ts.Client().Get(ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func sessionCookie(resp *http.Response) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == CookieName {
			return c
		}
	}
	return nil
}

func TestLoginRequiredWithoutSession(t *testing.T) {
	ts := newTestServer(t, obs.New(""), t.TempDir())

	if resp := statusOf(t, ts, "/api/state"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /api/state munkamenet nélkül: %d", resp.StatusCode)
	}
	resp := statusOf(t, ts, "/")
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/login" {
		t.Fatalf("GET / munkamenet nélkül: %d, Location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if resp := statusOf(t, ts, "/login"); resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /login: %d", resp.StatusCode)
	}
	if resp := statusOf(t, ts, "/style.css"); resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /style.css: %d", resp.StatusCode)
	}
	if resp, _ := postJSON(t, ts, "/api/scene", `{"sceneUuid":"x"}`); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("POST /api/scene munkamenet nélkül: %d", resp.StatusCode)
	}
}

func TestLoginSetsSecureCookie(t *testing.T) {
	ts := newTestServer(t, obs.New(""), t.TempDir())

	resp := login(t, ts, testPassword)
	c := sessionCookie(resp)
	if c == nil {
		t.Fatal("nincs munkamenet-cookie")
	}
	if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie attribútumok: Secure=%v HttpOnly=%v SameSite=%v", c.Secure, c.HttpOnly, c.SameSite)
	}
	if c.MaxAge != int(auth.SessionTTL/time.Second) {
		t.Fatalf("cookie MaxAge: %d", c.MaxAge)
	}
	if resp := statusOf(t, ts, "/api/state"); resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/state belépés után: %d", resp.StatusCode)
	}
	if resp := statusOf(t, ts, "/login"); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("GET /login belépve: %d (átirányítás várt)", resp.StatusCode)
	}
}

func TestLoginWrongPassword(t *testing.T) {
	ts := newTestServer(t, obs.New(""), t.TempDir())

	resp, body := postJSON(t, ts, "/login", `{"password":"rossz"}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("állapotkód: %d", resp.StatusCode)
	}
	if sessionCookie(resp) != nil {
		t.Fatal("rossz jelszóra is jött cookie")
	}
	if !strings.Contains(body, "Hibás jelszó.") {
		t.Fatalf("hibaüzenet: %s", body)
	}
	if resp := statusOf(t, ts, "/api/state"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("rossz jelszó után GET /api/state: %d", resp.StatusCode)
	}
}

func TestSessionFileHasNoRawToken(t *testing.T) {
	dir := t.TempDir()
	ts := newTestServer(t, obs.New(""), dir)

	c := sessionCookie(login(t, ts, testPassword))
	raw, err := os.ReadFile(filepath.Join(dir, auth.SessionsFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), c.Value) {
		t.Fatal("a sessions.json tartalmazza a nyers tokent")
	}
	if !strings.Contains(string(raw), "tokenHash") {
		t.Fatalf("a sessions.json nem tartalmazza a munkamenetet: %s", raw)
	}
}

func TestSessionSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	first := newTestServer(t, obs.New(""), dir)
	c := sessionCookie(login(t, first, testPassword))
	first.Close()

	// Új szerverpéldány ugyanazzal az adatmappával, a régi cookie-val.
	second := newTestServer(t, obs.New(""), dir)
	req, _ := http.NewRequest(http.MethodGet, second.URL+"/api/state", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: c.Value})
	resp, err := second.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("újraindítás után: %d", resp.StatusCode)
	}
}

func TestSessionExpiresAfter30DaysInactivity(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	ts := newTestServerWithClock(t, obs.New(""), t.TempDir(), func() time.Time { return now })
	login(t, ts, testPassword)

	now = now.Add(29 * 24 * time.Hour)
	if resp := statusOf(t, ts, "/api/state"); resp.StatusCode != http.StatusOK {
		t.Fatalf("29 nap után: %d", resp.StatusCode)
	}
	now = now.Add(auth.SessionTTL)
	if resp := statusOf(t, ts, "/api/state"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("30 nap inaktivitás után: %d", resp.StatusCode)
	}
}

func TestLogout(t *testing.T) {
	ts := newTestServer(t, obs.New(""), t.TempDir())
	login(t, ts, testPassword)

	if resp, body := postJSON(t, ts, "/logout", `{}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("kijelentkezés: %d %s", resp.StatusCode, body)
	}
	if resp := statusOf(t, ts, "/api/state"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("kijelentkezés után: %d", resp.StatusCode)
	}
	if resp, body := postJSON(t, ts, "/logout", `{}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("ismételt kijelentkezés: %d %s", resp.StatusCode, body)
	}
}

func TestLogoutInvalidatesTokenServerSide(t *testing.T) {
	ts := newTestServer(t, obs.New(""), t.TempDir())
	c := sessionCookie(login(t, ts, testPassword))
	postJSON(t, ts, "/logout", `{}`)

	// A régi token kézzel visszaküldve sem érvényes.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/state", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: c.Value})
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("kijelentkezett tokennel: %d", resp.StatusCode)
	}
}

func TestLoginRequiresJSONContentType(t *testing.T) {
	ts := newTestServer(t, obs.New(""), t.TempDir())
	login(t, ts, testPassword)

	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded"} {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/scene", strings.NewReader(`{"sceneUuid":"x"}`))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnsupportedMediaType {
			t.Errorf("Content-Type %q → %d, 415 várt", ct, resp.StatusCode)
		}
	}
}
