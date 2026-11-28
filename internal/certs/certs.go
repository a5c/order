// Package certs creates the loopback self-signed certificate used by orderd.
package certs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// Material is the on-disk certificate pair.
type Material struct {
	CertFile    string
	KeyFile     string
	Fingerprint string
}

// Ensure returns a usable ECDSA P-256 certificate, generating one on first run.
func Ensure(dir string) (Material, error) {
	certFile := filepath.Join(dir, "cert.pem")
	keyFile := filepath.Join(dir, "key.pem")
	if m, err := load(certFile, keyFile); err == nil {
		return m, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Material{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return Material{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "Order", Organization: []string{"Order homelab"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(10, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return Material{}, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return Material{}, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(certFile, certPEM, 0o644); err != nil {
		return Material{}, err
	}
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		return Material{}, err
	}
	sum := sha256.Sum256(der)
	return Material{CertFile: certFile, KeyFile: keyFile, Fingerprint: hex.EncodeToString(sum[:])}, nil
}

func load(certFile, keyFile string) (Material, error) {
	certPEM, err := os.ReadFile(certFile)
	if err != nil {
		return Material{}, err
	}
	if _, err := os.Stat(keyFile); err != nil {
		return Material{}, err
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return Material{}, errors.New("cert.pem is not PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return Material{}, err
	}
	if time.Now().After(cert.NotAfter.Add(-24 * time.Hour)) {
		return Material{}, fmt.Errorf("certificate expires %s", cert.NotAfter.Format(time.RFC3339))
	}
	sum := sha256.Sum256(cert.Raw)
	return Material{CertFile: certFile, KeyFile: keyFile, Fingerprint: hex.EncodeToString(sum[:])}, nil
}
