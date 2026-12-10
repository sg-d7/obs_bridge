// Package applog a bridge naplózását és az egypéldányos futást biztosítja:
// méretkorlátos, forgatott naplófájlt és zároló fájlt kezel az adatmappában.
package applog

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// FileName a naplófájl neve az adatmappában.
const FileName = "obs_bridge.log"

// Alapértékek: kb. 5 MB-onként forgat, és 3 régebbi fájl marad meg
// (obs_bridge.log.1 … obs_bridge.log.3).
const (
	DefaultMaxBytes = 5 << 20
	DefaultBackups  = 3
)

// Rotator méretkorlátos naplófájl-író. Ha a következő írás túllépné a
// korlátot, a fájlt átnevezi (.1, .2, …) és újat kezd. Párhuzamos használatra
// biztonságos.
type Rotator struct {
	path     string
	maxBytes int64
	backups  int

	mu   sync.Mutex
	file *os.File
	size int64
}

// Open megnyitja (vagy létrehozza) a naplófájlt a mappában, hozzáfűzésre.
func Open(dir string, maxBytes int64, backups int) (*Rotator, error) {
	r := &Rotator{path: filepath.Join(dir, FileName), maxBytes: maxBytes, backups: backups}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Rotator) open() error {
	f, err := os.OpenFile(r.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("a naplófájl nem nyitható meg (%s): %w", r.path, err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	r.file, r.size = f, info.Size()
	return nil
}

// Write a naplóba ír, szükség esetén forgatás után.
func (r *Rotator) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file == nil {
		return 0, os.ErrClosed
	}
	if r.size > 0 && r.size+int64(len(p)) > r.maxBytes {
		if err := r.rotate(); err != nil {
			// Forgatás nélkül is tovább naplózunk, inkább nő a fájl.
			fmt.Fprintf(os.Stderr, "a napló forgatása sikertelen: %v\n", err)
		}
	}
	n, err := r.file.Write(p)
	r.size += int64(n)
	return n, err
}

// rotate: log.N törlése, log.(i) → log.(i+1), log → log.1, új log.
func (r *Rotator) rotate() error {
	if err := r.file.Close(); err != nil {
		return err
	}
	r.file = nil
	name := func(i int) string { return fmt.Sprintf("%s.%d", r.path, i) }
	_ = os.Remove(name(r.backups))
	for i := r.backups - 1; i >= 1; i-- {
		if _, err := os.Stat(name(i)); err == nil {
			_ = os.Rename(name(i), name(i+1))
		}
	}
	renameErr := os.Rename(r.path, name(1))
	if err := r.open(); err != nil {
		return err
	}
	return renameErr
}

// Close lezárja a naplófájlt.
func (r *Rotator) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file == nil {
		return nil
	}
	err := r.file.Close()
	r.file = nil
	return err
}
