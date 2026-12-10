package server

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"obs_bridge/internal/auth"
	"obs_bridge/internal/config"
	"obs_bridge/internal/obs"
)

// secondClient egy másik eszközt utánoz: saját sütitárolóval lép be.
func secondClient(t *testing.T, ts *httptest.Server, password string) *http.Client {
	t.Helper()
	c := *ts.Client()
	c.Jar, _ = cookiejar.New(nil)
	resp, err := c.Post(ts.URL+"/login", "application/json", jsonBody(`{"password":"`+password+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("második eszköz belépése: %d", resp.StatusCode)
	}
	return &c
}

func TestPasswordChange(t *testing.T) {
	dir := t.TempDir()
	ts := newTestServer(t, obs.New(""), dir)
	login(t, ts, testPassword)
	other := secondClient(t, ts, testPassword)

	// Rossz jelenlegi jelszó: 403, a jelszó nem változik.
	if resp, body := postJSON(t, ts, "/api/settings/password", `{"currentPassword":"rossz","newPassword":"uj-jelszo-123"}`); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("rossz jelenlegi jelszó: %d %s", resp.StatusCode, body)
	}
	// Túl rövid új jelszó: 400.
	if resp, body := postJSON(t, ts, "/api/settings/password", `{"currentPassword":"`+testPassword+`","newPassword":"1234567"}`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("7 karakteres jelszó: %d %s", resp.StatusCode, body)
	}
	if resp := statusOf(t, ts, "/api/state"); resp.StatusCode != http.StatusOK {
		t.Fatal("sikertelen csere után a munkamenet megszűnt")
	}
	if resp, err := other.Get(ts.URL + "/api/state"); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatal("sikertelen csere után a másik munkamenet megszűnt")
	}

	resp, body := postJSON(t, ts, "/api/settings/password", `{"currentPassword":"`+testPassword+`","newPassword":"uj-jelszo-123"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("csere: %d %s", resp.StatusCode, body)
	}
	if resp := statusOf(t, ts, "/api/state"); resp.StatusCode != http.StatusOK {
		t.Fatalf("a cserélő munkamenete: %d", resp.StatusCode)
	}
	resp2, err := other.Get(ts.URL + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a másik munkamenet: %d, várt 401", resp2.StatusCode)
	}

	// Régi jelszóval sikertelen, újjal sikeres a belépés.
	if resp, _ := postJSON(t, ts, "/login", `{"password":"`+testPassword+`"}`); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("régi jelszó: %d", resp.StatusCode)
	}
	if resp, _ := postJSON(t, ts, "/login", `{"password":"uj-jelszo-123"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("új jelszó: %d", resp.StatusCode)
	}

	// A mentett konfigban és a munkamenet-fájlban is érvényes a változás.
	cfg, _, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !auth.CheckPassword(cfg.UI.PasswordBcrypt, "uj-jelszo-123") {
		t.Fatal("a konfigba nem az új jelszó került")
	}
}

func jsonBody(s string) *strings.Reader { return strings.NewReader(s) }
