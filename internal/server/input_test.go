package server

import (
	"net/http"
	"testing"
	"time"

	"obs_bridge/internal/obs"
	"obs_bridge/internal/obs/obstest"
)

func withInputs(fake *obstest.Server) {
	fake.SetInputs(
		obstest.Input{UUID: "uuid-mikrofon", Name: "Mikrofon", HasAudio: true, VolumeDb: -6},
		obstest.Input{UUID: "uuid-logo", Name: "Logó", HasAudio: false},
		obstest.Input{UUID: "uuid-asztal", Name: "Asztali hang", HasAudio: true, Muted: true, VolumeDb: -20},
	)
}

func findInput(s stateBody, uuid string) *obs.Input {
	for i := range s.Inputs {
		if s.Inputs[i].UUID == uuid {
			return &s.Inputs[i]
		}
	}
	return nil
}

func TestInputListOnlyAudio(t *testing.T) {
	_, ts := setupLive(t, withInputs)

	s := getState(t, ts)
	want := []obs.Input{
		{UUID: "uuid-mikrofon", Name: "Mikrofon", Muted: false, VolumeDb: -6},
		{UUID: "uuid-asztal", Name: "Asztali hang", Muted: true, VolumeDb: -20},
	}
	if len(s.Inputs) != len(want) || s.Inputs[0] != want[0] || s.Inputs[1] != want[1] {
		t.Fatalf("audio források: %+v, várt: %+v", s.Inputs, want)
	}
}

func TestInputMute(t *testing.T) {
	fake, ts := setupLive(t, withInputs)

	for i := 0; i < 2; i++ { // az ismételt kérés is 200
		resp, body := postJSON(t, ts, "/api/input/mute", `{"inputUuid":"uuid-mikrofon","muted":true}`)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%d. némítás: %d %s", i+1, resp.StatusCode, body)
		}
	}
	if n := len(fake.RequestsOf("SetInputMute")); n != 2 {
		t.Fatalf("SetInputMute kérések: %d", n)
	}
	if in := fake.InputState("uuid-mikrofon"); !in.Muted {
		t.Fatal("az OBS-ben nem némult el a forrás")
	}
	waitState(t, ts, time.Second, func(s stateBody) bool {
		in := findInput(s, "uuid-mikrofon")
		return in != nil && in.Muted
	})
}

func TestInputVolume(t *testing.T) {
	fake, ts := setupLive(t, withInputs)

	resp, body := postJSON(t, ts, "/api/input/volume", `{"inputUuid":"uuid-mikrofon","volumeDb":-12.5}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("hangerő: %d %s", resp.StatusCode, body)
	}
	if in := fake.InputState("uuid-mikrofon"); in.VolumeDb != -12.5 {
		t.Fatalf("az OBS hangereje: %v", in.VolumeDb)
	}
	waitState(t, ts, time.Second, func(s stateBody) bool {
		in := findInput(s, "uuid-mikrofon")
		return in != nil && in.VolumeDb == -12.5
	})

	// A tartomány határai érvényesek.
	for _, db := range []string{"-100", "0"} {
		if resp, body := postJSON(t, ts, "/api/input/volume", `{"inputUuid":"uuid-mikrofon","volumeDb":`+db+`}`); resp.StatusCode != http.StatusOK {
			t.Errorf("volumeDb %s → %d %s", db, resp.StatusCode, body)
		}
	}
}

func TestInputInvalidRequests(t *testing.T) {
	fake, ts := setupLive(t, withInputs)

	cases := map[string]struct {
		path, body string
		status     int
	}{
		"túl hangos":          {"/api/input/volume", `{"inputUuid":"uuid-mikrofon","volumeDb":5}`, 400},
		"túl halk":            {"/api/input/volume", `{"inputUuid":"uuid-mikrofon","volumeDb":-101}`, 400},
		"hiányzó hangerő":     {"/api/input/volume", `{"inputUuid":"uuid-mikrofon"}`, 400},
		"hiányzó muted":       {"/api/input/mute", `{"inputUuid":"uuid-mikrofon"}`, 400},
		"hiányzó UUID":        {"/api/input/mute", `{"muted":true}`, 400},
		"ismeretlen forrás":   {"/api/input/mute", `{"inputUuid":"nincs-ilyen","muted":true}`, 404},
		"hang nélküli forrás": {"/api/input/volume", `{"inputUuid":"uuid-logo","volumeDb":-3}`, 404},
	}
	for name, c := range cases {
		if resp, body := postJSON(t, ts, c.path, c.body); resp.StatusCode != c.status {
			t.Errorf("%s: %d (várt %d) %s", name, resp.StatusCode, c.status, body)
		}
	}
	if n := len(fake.RequestsOf("SetInputVolume")) + len(fake.RequestsOf("SetInputMute")); n != 0 {
		t.Fatalf("érvénytelen kérésekre %d OBS kérés ment", n)
	}
}

func TestInputVolumeChangedInOBSReachesSSE(t *testing.T) {
	fake, ts := setupLive(t, withInputs)
	es := openEvents(t, ts)

	fake.ChangeInputVolume("uuid-asztal", -3)
	es.waitFor(t, time.Second, "hangerő -3 dB", func(s stateBody) bool {
		in := findInput(s, "uuid-asztal")
		return in != nil && in.VolumeDb == -3
	})
}

func TestInputRenameAndRemoveInOBS(t *testing.T) {
	fake, ts := setupLive(t, withInputs)
	es := openEvents(t, ts)

	fake.Emit("InputNameChanged", map[string]any{
		"inputUuid": "uuid-mikrofon", "inputName": "Fő mikrofon", "oldInputName": "Mikrofon",
	})
	es.waitFor(t, time.Second, "átnevezett forrás", func(s stateBody) bool {
		in := findInput(s, "uuid-mikrofon")
		return in != nil && in.Name == "Fő mikrofon"
	})

	fake.Emit("InputRemoved", map[string]any{"inputUuid": "uuid-asztal", "inputName": "Asztali hang"})
	es.waitFor(t, time.Second, "törölt forrás", func(s stateBody) bool {
		return len(s.Inputs) == 1 && findInput(s, "uuid-asztal") == nil
	})
}
