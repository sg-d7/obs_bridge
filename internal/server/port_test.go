package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"obs_bridge/internal/obs"
)

func restartRequired(t *testing.T, path string, get func(string) *http.Response) bool {
	t.Helper()
	resp := get(path)
	defer resp.Body.Close()
	var body struct {
		RestartRequired bool `json:"restartRequired"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body.RestartRequired
}

func TestPortValidationAndRestartRequired(t *testing.T) {
	ts := newTestServer(t, obs.New(""), t.TempDir())
	login(t, ts, testPassword)
	get := func(path string) *http.Response {
		resp, err := ts.Client().Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	for _, p := range []string{"0", "70000", "-1", `"8443"`} {
		if resp, body := putSettings(t, ts, `{"port":`+p+`}`); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("port %s: %d %s", p, resp.StatusCode, body)
		}
	}
	if restartRequired(t, "/api/state", get) {
		t.Fatal("induláskor restartRequired:true")
	}

	if resp, body := putSettings(t, ts, `{"port":9443}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("port mentése: %d %s", resp.StatusCode, body)
	}
	if !restartRequired(t, "/api/state", get) || !restartRequired(t, "/api/settings", get) {
		t.Fatal("portváltás után nincs restartRequired")
	}

	if resp, body := putSettings(t, ts, `{"port":8443}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("port visszaírása: %d %s", resp.StatusCode, body)
	}
	if restartRequired(t, "/api/state", get) {
		t.Fatal("az eredeti port visszaírása után is restartRequired:true")
	}
}

func TestPortInvalidCertRejected(t *testing.T) {
	ts := newTestServer(t, obs.New(""), t.TempDir())
	login(t, ts, testPassword)

	for _, body := range []string{
		`{"tlsCertFile":"nincs.pem","tlsKeyFile":"nincs-kulcs.pem"}`,
		`{"tlsCertFile":"csak-cert.pem"}`,
	} {
		if resp, got := putSettings(t, ts, body); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, resp.StatusCode, got)
		}
	}
	// Mindkettő üres: önaláírt tanúsítvány, ez érvényes.
	if resp, got := putSettings(t, ts, `{"tlsCertFile":"","tlsKeyFile":""}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("üres tanúsítvány: %d %s", resp.StatusCode, got)
	}
}
