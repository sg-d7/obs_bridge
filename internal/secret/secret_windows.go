// Package secret a visszafejthető titkokat (az OBS jelszót) gépszintű Windows
// DPAPI-val titkosítja. A titkosított adat csak ugyanezen a gépen fejthető
// vissza, de ott bármely fiókból: így a kézi futtatás és a szolgáltatás
// (LocalService) ugyanazt a konfigot használhatja.
package secret

import (
	"encoding/base64"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ErrUndecryptable: a tárolt titok ezen a gépen nem fejthető vissza (pl. a
// konfigot másik gépről másolták, vagy sérült).
var ErrUndecryptable = errors.New("a titok ezen a gépen nem fejthető vissza")

// entropy alkalmazásspecifikus kiegészítő kulcsanyag: más program a saját
// DPAPI hívásával nem fejti vissza véletlenül a bridge titkait.
var entropy = []byte("obs_bridge/obs-password/v1")

// Encrypt titkosítja a szöveget, és base64 kódolással adja vissza.
func Encrypt(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	in := blob([]byte(plain))
	ent := blob(entropy)
	var out windows.DataBlob
	err := windows.CryptProtectData(&in, nil, &ent, 0, nil,
		windows.CRYPTPROTECT_LOCAL_MACHINE|windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	if err != nil {
		return "", fmt.Errorf("a titkosítás sikertelen: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return base64.StdEncoding.EncodeToString(bytesOf(out)), nil
}

// Decrypt visszafejti az Encrypt által készített szöveget. Üres bemenetre üres
// szöveget ad. Ha a titok nem fejthető vissza, ErrUndecryptable-t ad.
func Decrypt(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) == 0 {
		return "", ErrUndecryptable
	}
	in := blob(raw)
	ent := blob(entropy)
	var out windows.DataBlob
	err = windows.CryptUnprotectData(&in, nil, &ent, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUndecryptable, err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return string(bytesOf(out)), nil
}

func blob(b []byte) windows.DataBlob {
	if len(b) == 0 {
		return windows.DataBlob{}
	}
	return windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func bytesOf(b windows.DataBlob) []byte {
	if b.Data == nil || b.Size == 0 {
		return nil
	}
	return append([]byte(nil), unsafe.Slice(b.Data, b.Size)...)
}
