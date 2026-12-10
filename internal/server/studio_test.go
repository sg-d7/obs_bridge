package server

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestStudioSceneSelectSetsPreview(t *testing.T) {
	fake, ts := setupLive(t)
	fake.SetStudioMode(true)
	waitState(t, ts, time.Second, func(s stateBody) bool {
		return s.StudioMode && s.PreviewSceneUUID == "uuid-kamera"
	})

	resp, body := postJSON(t, ts, "/api/scene", `{"sceneUuid":"uuid-szunet"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("állapotkód: %d %s", resp.StatusCode, body)
	}
	reqs := fake.RequestsOf("SetCurrentPreviewScene")
	if len(reqs) != 1 || !strings.Contains(string(reqs[0].Data), `"uuid-szunet"`) {
		t.Fatalf("SetCurrentPreviewScene kérések: %+v", reqs)
	}
	if n := len(fake.RequestsOf("SetCurrentProgramScene")); n != 0 {
		t.Fatalf("Stúdió módban %d SetCurrentProgramScene kérés ment", n)
	}
	s := waitState(t, ts, time.Second, func(s stateBody) bool { return s.PreviewSceneUUID == "uuid-szunet" })
	if s.ProgramSceneUUID != "uuid-kamera" {
		t.Fatalf("az élő jelenet megváltozott: %q", s.ProgramSceneUUID)
	}
}

func TestStudioOffSceneSelectSetsProgram(t *testing.T) {
	fake, ts := setupLive(t)

	if resp, body := postJSON(t, ts, "/api/scene", `{"sceneUuid":"uuid-szunet"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("állapotkód: %d %s", resp.StatusCode, body)
	}
	if n := len(fake.RequestsOf("SetCurrentProgramScene")); n != 1 {
		t.Fatalf("SetCurrentProgramScene kérések: %d", n)
	}
	if n := len(fake.RequestsOf("SetCurrentPreviewScene")); n != 0 {
		t.Fatalf("Stúdió mód nélkül %d SetCurrentPreviewScene kérés ment", n)
	}
	if s := getState(t, ts); s.StudioMode || s.PreviewSceneUUID != "" {
		t.Fatalf("Stúdió mód nélküli állapot: %+v", s)
	}
}

func TestStudioTransition(t *testing.T) {
	fake, ts := setupLive(t)
	fake.SetStudioMode(true)
	waitState(t, ts, time.Second, func(s stateBody) bool { return s.StudioMode })
	postJSON(t, ts, "/api/scene", `{"sceneUuid":"uuid-szunet"}`)

	resp, body := postJSON(t, ts, "/api/transition", `{}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("átmenet: %d %s", resp.StatusCode, body)
	}
	if n := len(fake.RequestsOf("TriggerStudioModeTransition")); n != 1 {
		t.Fatalf("TriggerStudioModeTransition kérések: %d", n)
	}
	waitState(t, ts, time.Second, func(s stateBody) bool {
		return s.ProgramSceneUUID == "uuid-szunet" && s.PreviewSceneUUID == "uuid-kamera"
	})
}

func TestStudioTransitionWithoutStudioModeIs409(t *testing.T) {
	fake, ts := setupLive(t)

	resp, body := postJSON(t, ts, "/api/transition", `{}`)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("állapotkód: %d %s", resp.StatusCode, body)
	}
	if n := len(fake.RequestsOf("TriggerStudioModeTransition")); n != 0 {
		t.Fatalf("Stúdió mód nélkül %d átmenet kérés ment", n)
	}
}

func TestStudioModeEventsReachSSE(t *testing.T) {
	fake, ts := setupLive(t)
	es := openEvents(t, ts)
	es.waitFor(t, time.Second, "kezdeti állapot", func(stateBody) bool { return true })

	fake.SetStudioMode(true)
	es.waitFor(t, time.Second, "studioMode:true előnézettel", func(s stateBody) bool {
		return s.StudioMode && s.PreviewSceneUUID == "uuid-kamera"
	})

	fake.SetStudioMode(false)
	es.waitFor(t, time.Second, "studioMode:false előnézet nélkül", func(s stateBody) bool {
		return !s.StudioMode && s.PreviewSceneUUID == ""
	})
}
