package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"obs_bridge/internal/obs"
	"obs_bridge/internal/obs/obstest"
)

type stateBody struct {
	Connected        bool            `json:"connected"`
	Error            string          `json:"error"`
	Scenes           []obs.Scene     `json:"scenes"`
	ProgramSceneUUID string          `json:"programSceneUuid"`
	StudioMode       bool            `json:"studioMode"`
	PreviewSceneUUID string          `json:"previewSceneUuid"`
	ItemsSceneUUID   string          `json:"itemsSceneUuid"`
	Items            []obs.SceneItem `json:"items"`
	Inputs           []obs.Input     `json:"inputs"`
	Stream           obs.OutputState `json:"stream"`
	Record           obs.RecordState `json:"record"`
}

// setup egy hamis OBS-t, egy hozzá csatlakozó klienst és egy bejelentkezett
// klienssel használható tesztszervert indít.
func setup(t *testing.T) (*obstest.Server, *httptest.Server) {
	t.Helper()
	fake := obstest.New(t)
	fake.SetScenes(
		obstest.Scene{UUID: "uuid-kamera", Name: "Kamera"},
		obstest.Scene{UUID: "uuid-szunet", Name: "Szünet"},
	)
	client := obs.New(fake.Addr())
	if err := client.Connect(); err != nil {
		t.Fatalf("csatlakozás a hamis OBS-hez: %v", err)
	}
	t.Cleanup(client.Close)

	ts := newTestServer(t, client, t.TempDir())
	login(t, ts, testPassword)
	return fake, ts
}

func postScene(t *testing.T, ts *httptest.Server, body string) (*http.Response, string) {
	t.Helper()
	resp, err := ts.Client().Post(ts.URL+"/api/scene", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func getState(t *testing.T, ts *httptest.Server) stateBody {
	t.Helper()
	resp, err := ts.Client().Get(ts.URL + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/state: %d", resp.StatusCode)
	}
	var s stateBody
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSceneStateListsScenesInOBSOrder(t *testing.T) {
	_, ts := setup(t)

	s := getState(t, ts)
	if !s.Connected {
		t.Fatalf("connected=false: %s", s.Error)
	}
	want := []obs.Scene{{UUID: "uuid-kamera", Name: "Kamera"}, {UUID: "uuid-szunet", Name: "Szünet"}}
	if len(s.Scenes) != len(want) || s.Scenes[0] != want[0] || s.Scenes[1] != want[1] {
		t.Fatalf("jelenetek: %+v, várt: %+v", s.Scenes, want)
	}
	if s.ProgramSceneUUID != "uuid-kamera" {
		t.Fatalf("élő jelenet: %q", s.ProgramSceneUUID)
	}
}

func TestSceneSwitchSendsRequestToOBS(t *testing.T) {
	fake, ts := setup(t)

	resp, body := postScene(t, ts, `{"sceneUuid":"uuid-szunet"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("állapotkód: %d, törzs: %s", resp.StatusCode, body)
	}
	reqs := fake.RequestsOf("SetCurrentProgramScene")
	if len(reqs) != 1 || !strings.Contains(string(reqs[0].Data), `"uuid-szunet"`) {
		t.Fatalf("SetCurrentProgramScene kérések: %+v", reqs)
	}
	if fake.ProgramScene() != "uuid-szunet" {
		t.Fatalf("az OBS élő jelenete: %q", fake.ProgramScene())
	}
	if s := getState(t, ts); s.ProgramSceneUUID != "uuid-szunet" {
		t.Fatalf("az állapot élő jelenete: %q", s.ProgramSceneUUID)
	}
}

func TestSceneUnknownUUIDIs404(t *testing.T) {
	fake, ts := setup(t)

	resp, body := postScene(t, ts, `{"sceneUuid":"nincs-ilyen"}`)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("állapotkód: %d, törzs: %s", resp.StatusCode, body)
	}
	if n := len(fake.RequestsOf("SetCurrentProgramScene")); n != 0 {
		t.Fatalf("ismeretlen jelenetre %d kérés ment az OBS-nek", n)
	}
}

func TestSceneBadRequestIs400(t *testing.T) {
	_, ts := setup(t)

	for _, body := range []string{`{"sceneUuid":`, `{}`, `{"sceneUuid":""}`, `{"scene":"x"}`} {
		resp, got := postScene(t, ts, body)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s → %d, törzs: %s", body, resp.StatusCode, got)
		}
	}
}

func TestSceneOBSRejectionIs502(t *testing.T) {
	fake, ts := setup(t)
	fake.Fail("SetCurrentProgramScene", 702, "a jelenet nem váltható")

	resp, body := postScene(t, ts, `{"sceneUuid":"uuid-szunet"}`)
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("állapotkód: %d, törzs: %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "a jelenet nem váltható") {
		t.Fatalf("a hibaüzenet nem tartalmazza az OBS indoklását: %s", body)
	}
}

func TestSceneWithoutOBSIs503(t *testing.T) {
	ts := newTestServer(t, obs.New(""), t.TempDir())
	login(t, ts, testPassword)

	if s := getState(t, ts); s.Connected || s.Error == "" {
		t.Fatalf("állapot OBS nélkül: %+v", s)
	}
	resp, body := postScene(t, ts, `{"sceneUuid":"uuid-kamera"}`)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("állapotkód: %d, törzs: %s", resp.StatusCode, body)
	}
}

func TestSceneServesIndexPage(t *testing.T) {
	_, ts := setup(t)

	resp, err := ts.Client().Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "OBS Bridge") {
		t.Fatalf("GET / → %d: %s", resp.StatusCode, b)
	}
}
