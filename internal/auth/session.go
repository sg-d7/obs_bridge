package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"obs_bridge/internal/config"
)

// SessionsFile a munkamenetek fájlja az adatmappában.
const SessionsFile = "sessions.json"

// SessionTTL a munkamenet élettartama az utolsó használattól.
const SessionTTL = 30 * 24 * time.Hour

// persistInterval: ennél régebbi „utolsó használat” esetén kerül a frissítés a
// fájlba, így nem kell minden kérésnél írni.
const persistInterval = time.Hour

// Sessions a munkamenetek tárolója. A tokeneknek csak a SHA-256 hash-e kerül a
// memóriába és a fájlba. Párhuzamos használatra biztonságos.
type Sessions struct {
	path string
	now  func() time.Time

	mu       sync.Mutex
	lastUsed map[string]time.Time // token hash → utolsó használat
}

type sessionsFile struct {
	Version  int            `json:"version"`
	Sessions []sessionEntry `json:"sessions"`
}

type sessionEntry struct {
	TokenHash string    `json:"tokenHash"`
	LastUsed  time.Time `json:"lastUsed"`
}

// LoadSessions betölti a munkameneteket az adatmappából. A lejártakat törli.
// A now függvény az aktuális időt adja; nil esetén time.Now.
func LoadSessions(dir string, now func() time.Time) (*Sessions, error) {
	if now == nil {
		now = time.Now
	}
	s := &Sessions{path: filepath.Join(dir, SessionsFile), now: now, lastUsed: map[string]time.Time{}}

	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, fmt.Errorf("a munkamenetek nem olvashatók (%s): %w", s.path, err)
	}

	var f sessionsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("hibás munkamenet-fájl (%s): %w", s.path, err)
	}
	removed := false
	for _, e := range f.Sessions {
		if s.expired(e.LastUsed) {
			removed = true
			continue
		}
		s.lastUsed[e.TokenHash] = e.LastUsed
	}
	if removed {
		s.mu.Lock()
		err = s.saveLocked()
		s.mu.Unlock()
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Create új munkamenetet hoz létre, és visszaadja a tokent (a cookie értékét).
func (s *Sessions) Create() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastUsed[hashToken(token)] = s.now()
	if err := s.saveLocked(); err != nil {
		delete(s.lastUsed, hashToken(token))
		return "", err
	}
	return token, nil
}

// Touch ellenőrzi a tokent, és érvényes munkamenet esetén meghosszabbítja.
// A refreshed igaz, ha a meghosszabbítás a fájlba is bekerült; ilyenkor a
// hívónak érdemes a cookie lejáratát is frissítenie.
func (s *Sessions) Touch(token string) (valid, refreshed bool) {
	if token == "" {
		return false, false
	}
	h := hashToken(token)

	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.lastUsed[h]
	if !ok {
		return false, false
	}
	if s.expired(last) {
		delete(s.lastUsed, h)
		_ = s.saveLocked()
		return false, false
	}
	now := s.now()
	s.lastUsed[h] = now
	if now.Sub(last) < persistInterval {
		return true, false
	}
	return true, s.saveLocked() == nil
}

// Delete törli a munkamenetet. Nem létező tokenre is hiba nélkül tér vissza.
func (s *Sessions) Delete(token string) error {
	h := hashToken(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.lastUsed[h]; !ok {
		return nil
	}
	delete(s.lastUsed, h)
	return s.saveLocked()
}

// DeleteAllExcept a megadott token kivételével minden munkamenetet töröl
// (jelszócserekor).
func (s *Sessions) DeleteAllExcept(token string) error {
	keep := hashToken(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	for h := range s.lastUsed {
		if h != keep {
			delete(s.lastUsed, h)
		}
	}
	return s.saveLocked()
}

func (s *Sessions) expired(lastUsed time.Time) bool {
	return s.now().Sub(lastUsed) >= SessionTTL
}

func (s *Sessions) saveLocked() error {
	f := sessionsFile{Version: 1, Sessions: make([]sessionEntry, 0, len(s.lastUsed))}
	for h, t := range s.lastUsed {
		f.Sessions = append(f.Sessions, sessionEntry{TokenHash: h, LastUsed: t})
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(s.path, append(data, '\n'), 0o600)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
