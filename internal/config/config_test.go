package config

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadCreatesDefaults(t *testing.T) {
	dir := t.TempDir()

	cfg, created, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("created=false, pedig a fájl nem létezett")
	}
	if cfg.Version != 1 || cfg.Port != 8443 || cfg.OBS.Address != "" {
		t.Fatalf("váratlan alapértékek: %+v", cfg)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Fatalf("a config.json nem jött létre: %v", err)
	}

	again, created, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if created || !reflect.DeepEqual(again, cfg) {
		t.Fatalf("második betöltés: created=%v, cfg=%+v", created, again)
	}
}

func TestLoadInvalidJSONLeavesFileUntouched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	bad := []byte(`{"version": 1, "port": `)
	if err := os.WriteFile(path, bad, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, _, err := Load(dir); err == nil {
		t.Fatal("hibás JSON-ra nem jött hiba")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, bad) {
		t.Fatalf("a fájl megváltozott: %q", got)
	}
}

func TestSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg := Default()
	cfg.OBS.Address = "192.168.1.10:4455"
	if err := Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	got, _, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, cfg) {
		t.Fatalf("got %+v, want %+v", got, cfg)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("ideiglenes fájl maradt a mappában: %v", entries)
	}
}
