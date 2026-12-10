package applog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// LockFileName a zároló fájl neve az adatmappában.
const LockFileName = "obs_bridge.lock"

var (
	// ErrLocked: az adatmappából már fut egy példány.
	ErrLocked = errors.New("már fut egy példány")
	// ErrNotWritable: az adatmappa nem írható.
	ErrNotWritable = errors.New("az adatmappa nem írható")
)

// Lock a futó példány zárja. A fájlt kizárólagos (megosztás nélküli)
// megnyitással tartja, így a második példány megnyitási kísérlete hibát ad,
// és a fájlt sem módosítja. A zár a folyamat kilépésekor magától feloldódik.
type Lock struct {
	h windows.Handle
}

// AcquireLock megszerzi az adatmappa zárját. ErrLocked, ha már fut egy
// példány; ErrNotWritable, ha a mappa nem írható.
func AcquireLock(dir string) (*Lock, error) {
	path := filepath.Join(dir, LockFileName)
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
		windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	switch {
	case errors.Is(err, windows.ERROR_SHARING_VIOLATION), errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return nil, ErrLocked
	case errors.Is(err, windows.ERROR_ACCESS_DENIED), errors.Is(err, windows.ERROR_WRITE_PROTECT):
		return nil, fmt.Errorf("%w: %v", ErrNotWritable, err)
	case err != nil:
		return nil, fmt.Errorf("a zároló fájl nem hozható létre (%s): %w", path, err)
	}
	// Tájékoztatásul a folyamat azonosítója kerül a fájlba.
	_ = windows.SetEndOfFile(h)
	var written uint32
	_ = windows.WriteFile(h, []byte(fmt.Sprintf("%d\n", os.Getpid())), &written, nil)
	return &Lock{h: h}, nil
}

// Release feloldja a zárat.
func (l *Lock) Release() error {
	return windows.CloseHandle(l.h)
}
