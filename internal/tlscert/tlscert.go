// Package tlscert a felület HTTPS tanúsítványát kezeli: első indításkor önaláírt
// tanúsítványt generál, később ugyanazt tölti be.
package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"

	"obs_bridge/internal/config"
)

// A generált tanúsítvány fájlnevei az adatmappában.
const (
	CertFile = "cert.pem"
	KeyFile  = "key.pem"
)

const validity = 10 * 365 * 24 * time.Hour

// Load a konfig szerinti tanúsítványt tölti be: ha saját cert és kulcs van
// megadva, azt (ha nem tölthető be, hibát ad); egyébként a LoadOrCreate szerint
// az önaláírtat.
func Load(dir string, tc config.TLSConfig) (cert tls.Certificate, created bool, err error) {
	if tc.CertFile == "" && tc.KeyFile == "" {
		return LoadOrCreate(dir)
	}
	cert, err = LoadCustom(dir, tc)
	return cert, false, err
}

// LoadCustom betölti a saját tanúsítványt és kulcsot.
func LoadCustom(dir string, tc config.TLSConfig) (tls.Certificate, error) {
	if tc.CertFile == "" || tc.KeyFile == "" {
		return tls.Certificate{}, errors.New("a saját tanúsítványhoz a tanúsítvány és a kulcs fájlja is kell")
	}
	certPath, keyPath := Resolve(dir, tc.CertFile), Resolve(dir, tc.KeyFile)
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("a saját tanúsítvány nem tölthető be (%s, %s): %w", certPath, keyPath, err)
	}
	return cert, nil
}

// Resolve a relatív útvonalat az adatmappához képest értelmezi.
func Resolve(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

// LoadOrCreate betölti az adatmappában lévő tanúsítványt. Ha a cert.pem vagy a
// key.pem hiányzik, újat generál, elmenti, és created=true értéket ad vissza.
func LoadOrCreate(dir string) (cert tls.Certificate, created bool, err error) {
	certPath := filepath.Join(dir, CertFile)
	keyPath := filepath.Join(dir, KeyFile)

	if exists(certPath) && exists(keyPath) {
		cert, err = tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			return tls.Certificate{}, false, fmt.Errorf("a tanúsítvány nem tölthető be (%s): %w", certPath, err)
		}
		return cert, false, nil
	}

	certPEM, keyPEM, err := generate()
	if err != nil {
		return tls.Certificate{}, false, err
	}
	if err := config.WriteFileAtomic(keyPath, keyPEM, 0o600); err != nil {
		return tls.Certificate{}, false, err
	}
	if err := config.WriteFileAtomic(certPath, certPEM, 0o644); err != nil {
		return tls.Certificate{}, false, err
	}
	cert, err = tls.X509KeyPair(certPEM, keyPEM)
	return cert, true, err
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, os.ErrNotExist)
}

// generate önaláírt tanúsítványt készít a gép nevére, a localhost-ra és a gép IP-címeire.
func generate() (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}

	dnsNames := []string{"localhost"}
	if host, err := os.Hostname(); err == nil && host != "" {
		dnsNames = append(dnsNames, host)
	}

	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "OBS Bridge", Organization: []string{"OBS Bridge"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(validity),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              dnsNames,
		IPAddresses:           localIPs(),
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("tanúsítvány generálása sikertelen: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM, nil
}

// localIPs a loopback címeket és a gép összes interfészcímét adja vissza.
func localIPs() []net.IP {
	ips := []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ips
	}
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP.IsLoopback() || ipNet.IP.IsLinkLocalUnicast() {
			continue
		}
		ips = append(ips, ipNet.IP)
	}
	return ips
}
