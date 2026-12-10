package server

import (
	"net/http"
	"testing"
	"time"
)

func TestRecordPauseResume(t *testing.T) {
	fake, ts := setupLive(t)
	if resp, body := postJSON(t, ts, "/api/record", `{"action":"start"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("indítás: %d %s", resp.StatusCode, body)
	}
	waitState(t, ts, time.Second, func(s stateBody) bool { return s.Record.Active })

	if resp, body := postJSON(t, ts, "/api/record", `{"action":"pause"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("szüneteltetés: %d %s", resp.StatusCode, body)
	}
	if n := len(fake.RequestsOf("PauseRecord")); n != 1 {
		t.Fatalf("PauseRecord kérések: %d", n)
	}
	waitState(t, ts, time.Second, func(s stateBody) bool { return s.Record.Active && s.Record.Paused })

	// Ismételt szüneteltetés: 200, újabb kérés nélkül.
	if resp, body := postJSON(t, ts, "/api/record", `{"action":"pause"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("ismételt szüneteltetés: %d %s", resp.StatusCode, body)
	}
	if n := len(fake.RequestsOf("PauseRecord")); n != 1 {
		t.Fatalf("ismételt szüneteltetésre is ment kérés: %d", n)
	}

	if resp, body := postJSON(t, ts, "/api/record", `{"action":"resume"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("folytatás: %d %s", resp.StatusCode, body)
	}
	if n := len(fake.RequestsOf("ResumeRecord")); n != 1 {
		t.Fatalf("ResumeRecord kérések: %d", n)
	}
	waitState(t, ts, time.Second, func(s stateBody) bool { return s.Record.Active && !s.Record.Paused })
}

func TestRecordPauseWhenNotActiveIs409(t *testing.T) {
	fake, ts := setupLive(t)

	for _, action := range []string{"pause", "resume"} {
		resp, body := postJSON(t, ts, "/api/record", `{"action":"`+action+`"}`)
		if resp.StatusCode != http.StatusConflict {
			t.Errorf("%s nem futó felvételnél: %d %s", action, resp.StatusCode, body)
		}
	}
	if n := len(fake.RequestsOf("PauseRecord")) + len(fake.RequestsOf("ResumeRecord")); n != 0 {
		t.Fatalf("nem futó felvételre %d kérés ment", n)
	}
}

func TestRecordPausedDurationDoesNotAdvance(t *testing.T) {
	fake, ts := setupLive(t)
	fake.StartOutput("record")
	waitState(t, ts, time.Second, func(s stateBody) bool { return s.Record.Active })
	if resp, body := postJSON(t, ts, "/api/record", `{"action":"pause"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("szüneteltetés: %d %s", resp.StatusCode, body)
	}
	fake.SetOutputDuration("record", 5000)

	first := waitState(t, ts, time.Second, func(s stateBody) bool {
		return s.Record.Paused && s.Record.DurationMs == 5000
	})
	time.Sleep(150 * time.Millisecond)
	if again := getState(t, ts); again.Record.DurationMs != first.Record.DurationMs {
		t.Fatalf("szüneteltetve is lépett az időtartam: %d → %d", first.Record.DurationMs, again.Record.DurationMs)
	}
}

func TestRecordFileName(t *testing.T) {
	fake, ts := setupLive(t)
	fake.SetRecordPath(`C:\rec\2026-12-10 10-00-00.mkv`)

	if resp, body := postJSON(t, ts, "/api/record", `{"action":"start"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("indítás: %d %s", resp.StatusCode, body)
	}
	waitState(t, ts, time.Second, func(s stateBody) bool {
		return s.Record.Active && s.Record.FileName == "2026-12-10 10-00-00.mkv"
	})

	// Fájlváltás felvétel közben: az új név jelenik meg.
	fake.ChangeRecordFile("/home/obs/videok/2026-12-10 10-30-00.mkv")
	waitState(t, ts, time.Second, func(s stateBody) bool { return s.Record.FileName == "2026-12-10 10-30-00.mkv" })

	// Leállítás után az utoljára mentett fájl neve megmarad.
	if resp, body := postJSON(t, ts, "/api/record", `{"action":"stop"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("leállítás: %d %s", resp.StatusCode, body)
	}
	s := waitState(t, ts, time.Second, func(s stateBody) bool { return !s.Record.Active })
	if s.Record.FileName != "2026-12-10 10-30-00.mkv" {
		t.Fatalf("leállítás utáni fájlnév: %q", s.Record.FileName)
	}

	// Új indítás, amikor az OBS nem küld útvonalat: a név üres (a felületen „—”).
	fake.SetRecordPath("")
	if resp, body := postJSON(t, ts, "/api/record", `{"action":"start"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("újraindítás: %d %s", resp.StatusCode, body)
	}
	waitState(t, ts, time.Second, func(s stateBody) bool { return s.Record.Active && s.Record.FileName == "" })
}
