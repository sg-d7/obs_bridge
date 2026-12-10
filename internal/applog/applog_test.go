package applog

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotatorKeepsBackups(t *testing.T) {
	dir := t.TempDir()
	r, err := Open(dir, 100, 3)
	if err != nil {
		t.Fatal(err)
	}
	line := []byte(strings.Repeat("x", 39) + "\n") // 40 bájt: két sor fér egy fájlba
	for i := 0; i < 20; i++ {
		if _, err := r.Write(line); err != nil {
			t.Fatal(err)
		}
	}
	r.Close()

	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := []string{FileName, FileName + ".1", FileName + ".2", FileName + ".3"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("fájlok: %v, várt: %v", names, want)
	}
	for _, n := range want {
		info, _ := os.Stat(filepath.Join(dir, n))
		if info.Size() > 100 {
			t.Errorf("%s mérete %d > 100", n, info.Size())
		}
	}
}

func TestRotatorAppendsAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	for _, s := range []string{"első\n", "második\n"} {
		r, err := Open(dir, DefaultMaxBytes, DefaultBackups)
		if err != nil {
			t.Fatal(err)
		}
		r.Write([]byte(s))
		r.Close()
	}
	data, _ := os.ReadFile(filepath.Join(dir, FileName))
	if string(data) != "első\nmásodik\n" {
		t.Fatalf("napló: %q", data)
	}
}

func TestLockSecondInstanceFails(t *testing.T) {
	dir := t.TempDir()
	l, err := AcquireLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireLock(dir); !errors.Is(err, ErrLocked) {
		t.Fatalf("második zár: %v", err)
	}
	l.Release()
	l2, err := AcquireLock(dir)
	if err != nil {
		t.Fatalf("feloldás után: %v", err)
	}
	l2.Release()
}
