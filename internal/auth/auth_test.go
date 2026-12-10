package auth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"obs_bridge/internal/config"
)

func TestEnsurePasswordGeneratesOnce(t *testing.T) {
	dir := t.TempDir()
	cfg, _, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}

	pw, err := EnsurePassword(dir, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(pw) != GeneratedPasswordLength {
		t.Fatalf("a generált jelszó hossza %d", len(pw))
	}
	saved, _, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(saved.UI.PasswordBcrypt, pw) {
		t.Fatal("a mentett hash nem egyezik a generált jelszóval")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, config.FileName))
	if strings.Contains(string(raw), pw) {
		t.Fatal("a nyers jelszó bekerült a konfigba")
	}

	again, err := EnsurePassword(dir, &saved)
	if err != nil || again != "" {
		t.Fatalf("második hívás: %q, %v", again, err)
	}
}

func TestSessionsExpireAfterInactivity(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	s, err := LoadSessions(dir, clock)
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.Create()
	if err != nil {
		t.Fatal(err)
	}

	// 29 nap múlva még érvényes, és a használat meghosszabbítja.
	now = now.Add(29 * 24 * time.Hour)
	if ok, _ := s.Touch(token); !ok {
		t.Fatal("29 nap után érvénytelen")
	}
	now = now.Add(29 * 24 * time.Hour)
	if ok, _ := s.Touch(token); !ok {
		t.Fatal("használat után 29 nappal érvénytelen")
	}
	// 30 nap inaktivitás után lejár, újratöltés után sem éled fel.
	now = now.Add(SessionTTL)
	if ok, _ := s.Touch(token); ok {
		t.Fatal("30 nap inaktivitás után is érvényes")
	}
	reloaded, err := LoadSessions(dir, clock)
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := reloaded.Touch(token); ok {
		t.Fatal("újratöltés után feléledt a lejárt munkamenet")
	}
}

func TestLoadSessionsDropsExpired(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s, _ := LoadSessions(dir, func() time.Time { return now })
	if _, err := s.Create(); err != nil {
		t.Fatal(err)
	}

	later := now.Add(31 * 24 * time.Hour)
	if _, err := LoadSessions(dir, func() time.Time { return later }); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, SessionsFile))
	if strings.Contains(string(raw), "tokenHash") {
		t.Fatalf("a lejárt munkamenet a fájlban maradt: %s", raw)
	}
}
