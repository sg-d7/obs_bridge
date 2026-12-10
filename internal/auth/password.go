// Package auth a felületi jelszót és a munkameneteket kezeli.
package auth

import (
	"crypto/rand"
	"fmt"
	"math/big"

	"golang.org/x/crypto/bcrypt"

	"obs_bridge/internal/config"
)

// BcryptCost a felületi jelszó hash-elésének költsége.
const BcryptCost = 12

const passwordAlphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// GeneratedPasswordLength a generált első jelszó hossza.
const GeneratedPasswordLength = 16

// HashPassword bcrypt hash-t készít a jelszóból.
func HashPassword(password string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
	if err != nil {
		return "", err
	}
	return string(h), nil
}

// CheckPassword igaz, ha a jelszó egyezik a hash-sel.
func CheckPassword(hash, password string) bool {
	if hash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// GeneratePassword véletlen, könnyen begépelhető jelszót készít (a hasonló
// karakterek, pl. 0/O, 1/l/I kimaradnak).
func GeneratePassword() (string, error) {
	out := make([]byte, GeneratedPasswordLength)
	max := big.NewInt(int64(len(passwordAlphabet)))
	for i := range out {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = passwordAlphabet[n.Int64()]
	}
	return string(out), nil
}

// EnsurePassword ha a konfigban nincs felületi jelszó, generál egyet, a hash-ét
// elmenti a konfigba, és a jelszót visszaadja, hogy a hívó egyszer kiírhassa.
// Ha már van jelszó, üres szöveget ad vissza.
func EnsurePassword(dir string, cfg *config.Config) (string, error) {
	if cfg.UI.PasswordBcrypt != "" {
		return "", nil
	}
	password, err := GeneratePassword()
	if err != nil {
		return "", fmt.Errorf("a jelszó generálása sikertelen: %w", err)
	}
	hash, err := HashPassword(password)
	if err != nil {
		return "", err
	}
	updated := *cfg
	updated.UI.PasswordBcrypt = hash
	if err := config.Save(dir, updated); err != nil {
		return "", err
	}
	*cfg = updated
	return password, nil
}
