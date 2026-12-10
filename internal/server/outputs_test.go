package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"obs_bridge/internal/obs"
)

func TestStreamStartSendsRequestAndBecomesActive(t *testing.T) {
	fake, ts := setupLive(t)

	resp, body := postJSON(t, ts, "/api/stream", `{"action":"start"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("állapotkód: %d %s", resp.StatusCode, body)
	}
	if n := len(fake.RequestsOf("StartStream")); n != 1 {
		t.Fatalf("StartStream kérések: %d", n)
	}
	waitState(t, ts, time.Second, func(s stateBody) bool { return s.Stream.Active })

	resp, body = postJSON(t, ts, "/api/stream", `{"action":"stop"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("leállítás: %d %s", resp.StatusCode, body)
	}
	if n := len(fake.RequestsOf("StopStream")); n != 1 {
		t.Fatalf("StopStream kérések: %d", n)
	}
	waitState(t, ts, time.Second, func(s stateBody) bool { return !s.Stream.Active })
}

func TestStreamStopWhenNotRunningIsNoop(t *testing.T) {
	fake, ts := setupLive(t)

	for i := 0; i < 2; i++ {
		resp, body := postJSON(t, ts, "/api/stream", `{"action":"stop"}`)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%d. leállítás: %d %s", i+1, resp.StatusCode, body)
		}
	}
	if n := len(fake.RequestsOf("StopStream")); n != 0 {
		t.Fatalf("nem futó streamre %d StopStream kérés ment", n)
	}
}

func TestStreamStartWhenRunningIsNoop(t *testing.T) {
	fake, ts := setupLive(t)
	fake.StartOutput("stream")
	waitState(t, ts, time.Second, func(s stateBody) bool { return s.Stream.Active })

	resp, body := postJSON(t, ts, "/api/stream", `{"action":"start"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("állapotkód: %d %s", resp.StatusCode, body)
	}
	if n := len(fake.RequestsOf("StartStream")); n != 0 {
		t.Fatalf("futó streamre %d StartStream kérés ment", n)
	}
}

func TestStreamInvalidAction(t *testing.T) {
	fake, ts := setupLive(t)

	for _, body := range []string{`{"action":"toggle"}`, `{}`, `{"action":`, `{"action":"start","x":1}`} {
		if resp, got := postJSON(t, ts, "/api/stream", body); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s → %d %s", body, resp.StatusCode, got)
		}
	}
	if n := len(fake.RequestsOf("StartStream")) + len(fake.RequestsOf("StopStream")); n != 0 {
		t.Fatalf("érvénytelen kérésre %d OBS kérés ment", n)
	}
}

func TestRecordStartStop(t *testing.T) {
	fake, ts := setupLive(t)

	if resp, body := postJSON(t, ts, "/api/record", `{"action":"start"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("indítás: %d %s", resp.StatusCode, body)
	}
	waitState(t, ts, time.Second, func(s stateBody) bool { return s.Record.Active && !s.Stream.Active })

	if resp, body := postJSON(t, ts, "/api/record", `{"action":"stop"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("leállítás: %d %s", resp.StatusCode, body)
	}
	waitState(t, ts, time.Second, func(s stateBody) bool { return !s.Record.Active })

	// Ismételt leállítás: 200, és nem megy újabb kérés.
	if resp, body := postJSON(t, ts, "/api/record", `{"action":"stop"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("ismételt leállítás: %d %s", resp.StatusCode, body)
	}
	if got := []int{len(fake.RequestsOf("StartRecord")), len(fake.RequestsOf("StopRecord"))}; got[0] != 1 || got[1] != 1 {
		t.Fatalf("StartRecord/StopRecord kérések: %v", got)
	}
	if resp, got := postJSON(t, ts, "/api/stream", `{"action":"pause"}`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("a stream nem szüneteltethető, mégis → %d %s", resp.StatusCode, got)
	}
}

func TestRecordDurationSyncsWithOBS(t *testing.T) {
	fake, ts := setupLive(t)
	fake.StartOutput("record")
	fake.SetOutputDuration("record", 123456)

	// A szinkronizálás után az időtartam az OBS értékéből indul, és helyben lép.
	s := waitState(t, ts, time.Second, func(s stateBody) bool {
		return s.Record.Active && s.Record.DurationMs >= 123456
	})
	if s.Record.DurationMs > 123456+2000 {
		t.Fatalf("időtartam: %d ms, kb. 123456 várt", s.Record.DurationMs)
	}
}

func TestStreamOBSRejectionIs502(t *testing.T) {
	fake, ts := setupLive(t)
	fake.Fail("StartStream", 702, "nincs beállítva streamszolgáltatás")

	resp, body := postJSON(t, ts, "/api/stream", `{"action":"start"}`)
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(body, "nincs beállítva streamszolgáltatás") {
		t.Fatalf("válasz: %d %s", resp.StatusCode, body)
	}
}

func TestStreamWithoutOBSIs503(t *testing.T) {
	ts := newTestServer(t, obs.New(""), t.TempDir())
	login(t, ts, testPassword)

	for _, path := range []string{"/api/stream", "/api/record"} {
		if resp, body := postJSON(t, ts, path, `{"action":"start"}`); resp.StatusCode != http.StatusServiceUnavailable {
			t.Errorf("%s OBS nélkül: %d %s", path, resp.StatusCode, body)
		}
	}
}
