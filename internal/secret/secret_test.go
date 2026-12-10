package secret

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestSecretRoundTrip(t *testing.T) {
	for _, plain := range []string{"titok", "ékezetes jelszó ŐŰ", strings.Repeat("x", 500)} {
		enc, err := Encrypt(plain)
		if err != nil {
			t.Fatal(err)
		}
		if enc == "" || strings.Contains(enc, plain) {
			t.Fatalf("a titkosított érték gyanús: %q", enc)
		}
		got, err := Decrypt(enc)
		if err != nil {
			t.Fatal(err)
		}
		if got != plain {
			t.Fatalf("visszafejtve %q, várt %q", got, plain)
		}
	}
}

func TestSecretEmpty(t *testing.T) {
	enc, err := Encrypt("")
	if err != nil || enc != "" {
		t.Fatalf("Encrypt(\"\") = %q, %v", enc, err)
	}
	dec, err := Decrypt("")
	if err != nil || dec != "" {
		t.Fatalf("Decrypt(\"\") = %q, %v", dec, err)
	}
}

func TestSecretUndecryptable(t *testing.T) {
	enc, err := Encrypt("titok")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(enc)
	raw[len(raw)-1] ^= 0xff // sérült blob

	for name, in := range map[string]string{
		"nem base64":  "%%%nem-base64%%%",
		"idegen adat": base64.StdEncoding.EncodeToString([]byte("nem DPAPI blob")),
		"sérült blob": base64.StdEncoding.EncodeToString(raw),
	} {
		if _, err := Decrypt(in); !errors.Is(err, ErrUndecryptable) {
			t.Errorf("%s: hiba = %v, ErrUndecryptable várt", name, err)
		}
	}
}
