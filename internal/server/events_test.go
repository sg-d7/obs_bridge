package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"obs_bridge/internal/obs"
	"obs_bridge/internal/obs/obstest"
)

// eventStream egy megnyitott SSE folyam állapotüzeneteit olvassa.
type eventStream struct {
	states chan stateBody
	cancel context.CancelFunc
}

func openEvents(t *testing.T, ts *httptest.Server) *eventStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	resp, err := ts.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		cancel()
		t.Fatalf("GET /api/events: %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		cancel()
		t.Fatalf("Content-Type: %q", ct)
	}

	es := &eventStream{states: make(chan stateBody, 100), cancel: cancel}
	go func() {
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			line := sc.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var s stateBody
			if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &s) == nil {
				es.states <- s
			}
		}
	}()
	t.Cleanup(cancel)
	return es
}

// waitFor addig olvassa a folyamot, amíg a feltétel teljesül, legfeljebb timeout ideig.
func (es *eventStream) waitFor(t *testing.T, timeout time.Duration, what string, ok func(stateBody) bool) stateBody {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case s := <-es.states:
			if ok(s) {
				return s
			}
		case <-deadline:
			t.Fatalf("%v alatt nem érkezett SSE állapot: %s", timeout, what)
		}
	}
}

// setupLive egy futó (újracsatlakozó) OBS klienssel indít tesztszervert, rövid backoff-fal.
// A configure függvények a csatlakozás előtt állíthatják be a hamis OBS-t.
func setupLive(t *testing.T, configure ...func(*obstest.Server)) (*obstest.Server, *httptest.Server) {
	t.Helper()
	fake := obstest.New(t)
	fake.SetScenes(
		obstest.Scene{UUID: "uuid-kamera", Name: "Kamera"},
		obstest.Scene{UUID: "uuid-szunet", Name: "Szünet"},
	)
	for _, f := range configure {
		f(fake)
	}
	client := obs.New(fake.Addr())
	client.MinBackoff = 20 * time.Millisecond
	client.MaxBackoff = 100 * time.Millisecond
	client.SyncInterval = 20 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		client.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	ts := newTestServer(t, client, t.TempDir())
	login(t, ts, testPassword)
	waitState(t, ts, 2*time.Second, func(s stateBody) bool { return s.Connected })
	return fake, ts
}

// waitState a GET /api/state-et kérdezi, amíg a feltétel nem teljesül.
func waitState(t *testing.T, ts *httptest.Server, timeout time.Duration, ok func(stateBody) bool) stateBody {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		s := getState(t, ts)
		if ok(s) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("%v alatt nem állt be a várt állapot; utolsó: %+v", timeout, s)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestEventsSendInitialState(t *testing.T) {
	_, ts := setupLive(t)
	es := openEvents(t, ts)

	s := es.waitFor(t, time.Second, "kezdeti állapot", func(stateBody) bool { return true })
	if !s.Connected || len(s.Scenes) != 2 || s.ProgramSceneUUID != "uuid-kamera" {
		t.Fatalf("kezdeti állapot: %+v", s)
	}
}

func TestEventsProgramSceneChangeInOBS(t *testing.T) {
	fake, ts := setupLive(t)
	es := openEvents(t, ts)
	es.waitFor(t, time.Second, "kezdeti állapot", func(stateBody) bool { return true })

	fake.SwitchProgramScene("uuid-szunet")
	es.waitFor(t, time.Second, "élő jelenet: uuid-szunet", func(s stateBody) bool {
		return s.ProgramSceneUUID == "uuid-szunet"
	})
	if s := getState(t, ts); s.ProgramSceneUUID != "uuid-szunet" {
		t.Fatalf("GET /api/state élő jelenete: %q", s.ProgramSceneUUID)
	}
}

func TestEventsSceneCreatedAndRenamed(t *testing.T) {
	fake, ts := setupLive(t)
	es := openEvents(t, ts)

	fake.AddScene(obstest.Scene{UUID: "uuid-intro", Name: "Intro"})
	es.waitFor(t, time.Second, "új jelenet a lista tetején", func(s stateBody) bool {
		return len(s.Scenes) == 3 && s.Scenes[0].UUID == "uuid-intro"
	})

	fake.RenameScene("uuid-szunet", "Kávészünet")
	es.waitFor(t, time.Second, "átnevezett jelenet", func(s stateBody) bool {
		for _, sc := range s.Scenes {
			if sc.UUID == "uuid-szunet" {
				return sc.Name == "Kávészünet"
			}
		}
		return false
	})
}

func TestReconnectAfterOBSRestart(t *testing.T) {
	fake, ts := setupLive(t)
	es := openEvents(t, ts)

	fake.Stop()
	s := es.waitFor(t, time.Second, "connected:false", func(s stateBody) bool { return !s.Connected })
	if s.Error == "" {
		t.Fatal("kapcsolat nélkül üres a hibaok")
	}
	if resp, body := postJSON(t, ts, "/api/scene", `{"sceneUuid":"uuid-kamera"}`); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("POST /api/scene OBS nélkül: %d %s", resp.StatusCode, body)
	}

	fake.Start(t)
	es.waitFor(t, 2*time.Second, "újracsatlakozás", func(s stateBody) bool {
		return s.Connected && len(s.Scenes) == 2
	})
	if resp, body := postJSON(t, ts, "/api/scene", `{"sceneUuid":"uuid-szunet"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/scene újracsatlakozás után: %d %s", resp.StatusCode, body)
	}
}

func TestEventsRequireSession(t *testing.T) {
	ts := newTestServer(t, obs.New(""), t.TempDir())
	if resp := statusOf(t, ts, "/api/events"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /api/events munkamenet nélkül: %d", resp.StatusCode)
	}
}

func TestEventsKeepalive(t *testing.T) {
	old := KeepaliveInterval
	KeepaliveInterval = 20 * time.Millisecond
	t.Cleanup(func() { KeepaliveInterval = old })

	ts := newTestServer(t, obs.New(""), t.TempDir())
	login(t, ts, testPassword)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if sc.Text() == ": keepalive" {
			return
		}
	}
	t.Fatal("nem érkezett keepalive üzenet")
}
