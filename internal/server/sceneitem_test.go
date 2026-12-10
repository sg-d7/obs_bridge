package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"obs_bridge/internal/obs"
	"obs_bridge/internal/obs/obstest"
)

// withItems a Kamera jelenetbe egy forrást, egy kételemű csoportot és egy
// beágyazott jelenetet tesz; a Szünet jelenetbe egyetlen feliratot.
func withItems(fake *obstest.Server) {
	fake.SetSceneItems("uuid-kamera",
		obstest.Item{ID: 1, Name: "Webkamera", Enabled: true},
		obstest.Item{ID: 2, Name: "Feliratok", Enabled: true, Children: []obstest.Item{
			{ID: 1, Name: "Név", Enabled: true},
			{ID: 2, Name: "Cím", Enabled: false},
		}},
		obstest.Item{ID: 3, Name: "Beágyazott", Enabled: true, IsScene: true},
	)
	fake.SetSceneItems("uuid-szunet", obstest.Item{ID: 7, Name: "Szünet felirat", Enabled: true})
	fake.SetSceneItems("uuid-belso", obstest.Item{ID: 9, Name: "Belső elem", Enabled: true})
}

func TestSceneItemListWithGroups(t *testing.T) {
	_, ts := setupLive(t, withItems)

	s := getState(t, ts)
	want := []obs.SceneItem{
		{ID: 1, Name: "Webkamera", Enabled: true},
		{ID: 2, Name: "Feliratok", Enabled: true, IsGroup: true},
		{ID: 1, Name: "Név", Enabled: true, Group: "Feliratok"},
		{ID: 2, Name: "Cím", Enabled: false, Group: "Feliratok"},
		{ID: 3, Name: "Beágyazott", Enabled: true},
	}
	if s.ItemsSceneUUID != "uuid-kamera" {
		t.Fatalf("elemek jelenete: %q", s.ItemsSceneUUID)
	}
	if len(s.Items) != len(want) {
		t.Fatalf("elemek: %+v", s.Items)
	}
	for i := range want {
		if s.Items[i] != want[i] {
			t.Errorf("%d. elem: %+v, várt: %+v", i, s.Items[i], want[i])
		}
	}
	for _, it := range s.Items {
		if it.Name == "Belső elem" {
			t.Fatal("a beágyazott jelenet elemei is megjelentek")
		}
	}
}

func TestSceneItemToggle(t *testing.T) {
	fake, ts := setupLive(t, withItems)

	resp, body := postJSON(t, ts, "/api/sceneitem", `{"sceneUuid":"uuid-kamera","sceneItemId":1,"enabled":false}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("legfelső szintű elem: %d %s", resp.StatusCode, body)
	}
	reqs := fake.RequestsOf("SetSceneItemEnabled")
	if len(reqs) != 1 || !strings.Contains(string(reqs[0].Data), `"sceneUuid":"uuid-kamera"`) {
		t.Fatalf("SetSceneItemEnabled: %+v", reqs)
	}
	if fake.ItemEnabled("uuid-kamera", "", 1) {
		t.Fatal("az OBS-ben nem rejtődött el az elem")
	}

	resp, body = postJSON(t, ts, "/api/sceneitem", `{"sceneUuid":"uuid-kamera","groupName":"Feliratok","sceneItemId":2,"enabled":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("csoportelem: %d %s", resp.StatusCode, body)
	}
	reqs = fake.RequestsOf("SetSceneItemEnabled")
	if len(reqs) != 2 || !strings.Contains(string(reqs[1].Data), `"sceneName":"Feliratok"`) {
		t.Fatalf("csoportelem kérése: %+v", reqs)
	}
	if !fake.ItemEnabled("uuid-kamera", "Feliratok", 2) {
		t.Fatal("az OBS-ben nem lett látható a csoportelem")
	}
	waitState(t, ts, time.Second, func(s stateBody) bool {
		for _, it := range s.Items {
			if it.Group == "Feliratok" && it.ID == 2 {
				return it.Enabled
			}
		}
		return false
	})
}

func TestSceneItemInvalid(t *testing.T) {
	fake, ts := setupLive(t, withItems)

	cases := map[string]struct {
		body   string
		status int
	}{
		"ismeretlen azonosító": {`{"sceneUuid":"uuid-kamera","sceneItemId":99,"enabled":true}`, 404},
		"ismeretlen csoport":   {`{"sceneUuid":"uuid-kamera","groupName":"Nincs","sceneItemId":1,"enabled":true}`, 404},
		"nem szerkesztett":     {`{"sceneUuid":"uuid-szunet","sceneItemId":7,"enabled":false}`, 404},
		"hiányzó enabled":      {`{"sceneUuid":"uuid-kamera","sceneItemId":1}`, 400},
		"hiányzó azonosító":    {`{"sceneUuid":"uuid-kamera","enabled":true}`, 400},
	}
	for name, c := range cases {
		if resp, body := postJSON(t, ts, "/api/sceneitem", c.body); resp.StatusCode != c.status {
			t.Errorf("%s: %d (várt %d) %s", name, resp.StatusCode, c.status, body)
		}
	}
	if n := len(fake.RequestsOf("SetSceneItemEnabled")); n != 0 {
		t.Fatalf("érvénytelen kérésekre %d OBS kérés ment", n)
	}
}

func TestSceneItemListFollowsEditedScene(t *testing.T) {
	fake, ts := setupLive(t, withItems)

	// Stúdió mód nélkül az élő jelenet váltása cseréli a listát.
	fake.SwitchProgramScene("uuid-szunet")
	waitState(t, ts, time.Second, func(s stateBody) bool {
		return s.ItemsSceneUUID == "uuid-szunet" && len(s.Items) == 1 && s.Items[0].Name == "Szünet felirat"
	})

	// Stúdió módban az előnézet váltása cseréli a listát, az élő jelenet nem.
	fake.SetStudioMode(true)
	waitState(t, ts, time.Second, func(s stateBody) bool { return s.StudioMode })
	if resp, body := postJSON(t, ts, "/api/scene", `{"sceneUuid":"uuid-kamera"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("előnézet: %d %s", resp.StatusCode, body)
	}
	s := waitState(t, ts, time.Second, func(s stateBody) bool {
		return s.ItemsSceneUUID == "uuid-kamera" && len(s.Items) == 5
	})
	if s.ProgramSceneUUID != "uuid-szunet" {
		t.Fatalf("az élő jelenet megváltozott: %q", s.ProgramSceneUUID)
	}
}

func TestSceneItemEnableEventFromOBS(t *testing.T) {
	fake, ts := setupLive(t, withItems)
	es := openEvents(t, ts)

	fake.Emit("SceneItemEnableStateChanged", map[string]any{
		"sceneUuid": "grp-Feliratok", "sceneName": "Feliratok", "sceneItemId": 1, "sceneItemEnabled": false,
	})
	es.waitFor(t, time.Second, "csoportelem elrejtve", func(s stateBody) bool {
		for _, it := range s.Items {
			if it.Group == "Feliratok" && it.ID == 1 {
				return !it.Enabled
			}
		}
		return false
	})
}
