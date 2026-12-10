// Package config a bridge beállításait tölti be és menti a config.json fájlba.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// FileName a konfigfájl neve az adatmappában.
const FileName = "config.json"

// CurrentVersion a konfigfájl formátumának aktuális verziója.
const CurrentVersion = 1

// DefaultPort a felület alapértelmezett HTTPS portja.
const DefaultPort = 8443

// Config a config.json tartalma.
type Config struct {
	Version int       `json:"version"`
	Port    int       `json:"port"`
	TLS     TLSConfig `json:"tls"`
	OBS     OBSConfig `json:"obs"`
	UI      UIConfig  `json:"ui"`
}

// UIConfig a webfelület beállításai.
type UIConfig struct {
	// PasswordBcrypt a felületi jelszó bcrypt hash-e. Üres, ha még nincs jelszó.
	PasswordBcrypt string `json:"passwordBcrypt"`
	// HiddenScenes és HiddenInputs az elrejtett jelenetek és audio források
	// OBS UUID-jai. Nem létező UUID maradhat a listában.
	HiddenScenes []string `json:"hiddenScenes"`
	HiddenInputs []string `json:"hiddenInputs"`
}

// TLSConfig a saját tanúsítvány fájljai. Ha mindkettő üres, a bridge az
// adatmappában lévő önaláírt tanúsítványt használja. Relatív útvonal az
// adatmappához képest értendő.
type TLSConfig struct {
	CertFile string `json:"certFile"`
	KeyFile  string `json:"keyFile"`
}

// OBSConfig az OBS kapcsolat beállításai.
type OBSConfig struct {
	// Address az OBS WebSocket szerver címe host:port formában. Üres, ha még nincs beállítva.
	Address string `json:"address"`
	// PasswordDPAPI az OBS jelszó gépszintű DPAPI-val titkosítva, base64
	// kódolással (lásd internal/secret). Üres, ha nincs jelszó.
	PasswordDPAPI string `json:"passwordDpapi"`
}

// Default az alapértelmezett beállításokat adja vissza.
func Default() Config {
	return Config{Version: CurrentVersion, Port: DefaultPort}
}

// Load betölti a konfigot a megadott mappából. Ha a fájl nem létezik, alapértékekkel
// létrehozza, és created=true értéket ad vissza. Hibás tartalom esetén hibát ad,
// és a fájlt nem módosítja.
func Load(dir string) (cfg Config, created bool, err error) {
	path := filepath.Join(dir, FileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		cfg = Default()
		if err := Save(dir, cfg); err != nil {
			return Config{}, false, err
		}
		return cfg, true, nil
	}
	if err != nil {
		return Config{}, false, fmt.Errorf("a konfig nem olvasható (%s): %w", path, err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, false, fmt.Errorf("hibás konfigfájl (%s): %w", path, err)
	}
	if cfg.Version != CurrentVersion {
		return Config{}, false, fmt.Errorf("ismeretlen konfig verzió (%s): %d", path, cfg.Version)
	}
	if !ValidPort(cfg.Port) {
		return Config{}, false, fmt.Errorf("érvénytelen port a konfigban (%s): %d", path, cfg.Port)
	}
	return cfg, false, nil
}

// Save atomikusan menti a konfigot: ideiglenes fájlba ír, majd átnevezi, így egy
// félbeszakadt írás nem rontja el a meglévő fájlt.
func Save(dir string, cfg Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(filepath.Join(dir, FileName), append(data, '\n'), 0o600)
}

// WriteFileAtomic ideiglenes fájlon keresztül, átnevezéssel írja a fájlt.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("ideiglenes fájl nem hozható létre: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // sikeres átnevezés után már nem létezik

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("a fájl nem írható (%s): %w", path, err)
	}
	return nil
}

// ValidPort igaz, ha a port 1 és 65535 közé esik.
func ValidPort(port int) bool { return port >= 1 && port <= 65535 }
