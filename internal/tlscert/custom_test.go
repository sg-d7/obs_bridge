package tlscert

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"obs_bridge/internal/config"
)

// writeCustom saját tanúsítványt ír a mappába, és visszaadja az ujjlenyomatát.
func writeCustom(t *testing.T, dir string) [32]byte {
	t.Helper()
	certPEM, keyPEM, err := generate()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sajat.pem"), certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sajat-kulcs.pem"), keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	c, _, err := Load(dir, config.TLSConfig{CertFile: filepath.Join(dir, "sajat.pem"), KeyFile: filepath.Join(dir, "sajat-kulcs.pem")})
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(c.Certificate[0])
}

func TestTLSCustomCertificateIsUsed(t *testing.T) {
	dir := t.TempDir()
	want := writeCustom(t, dir)

	// Relatív útvonal az adatmappához képest.
	cert, created, err := Load(dir, config.TLSConfig{CertFile: "sajat.pem", KeyFile: "sajat-kulcs.pem"})
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("saját tanúsítványnál nem szabad generálni")
	}
	if sha256.Sum256(cert.Certificate[0]) != want {
		t.Fatal("nem a saját tanúsítvány töltődött be")
	}
	if _, err := os.Stat(filepath.Join(dir, CertFile)); !os.IsNotExist(err) {
		t.Fatal("saját tanúsítvány mellett önaláírt is készült")
	}
}

func TestTLSMissingCustomCertFails(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []config.TLSConfig{
		{CertFile: "nincs.pem", KeyFile: "nincs-kulcs.pem"},
		{CertFile: "nincs.pem"},
	} {
		if _, _, err := Load(dir, tc); err == nil {
			t.Errorf("%+v: nincs hiba", tc)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, CertFile)); !os.IsNotExist(err) {
		t.Fatal("hibás saját tanúsítványnál önaláírt készült")
	}
}

func TestTLSWithoutCustomUsesSelfSigned(t *testing.T) {
	dir := t.TempDir()
	if _, created, err := Load(dir, config.TLSConfig{}); err != nil || !created {
		t.Fatalf("önaláírt: created=%v err=%v", created, err)
	}
}
