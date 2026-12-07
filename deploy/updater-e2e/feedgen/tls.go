package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

const (
	tlsLifetime    = 30 * 24 * time.Hour
	tlsFileMode    = 0o600
	tlsDirMode     = 0o755
	serialBitCount = 62
)

func writePEM(path, kind string, der []byte) error {
	return os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), tlsFileMode)
}

func serial() (*big.Int, error) {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), serialBitCount))
	if err != nil {
		return nil, fmt.Errorf("make a serial number: %w", err)
	}
	return n, nil
}

func writeTLS(dir, host string, now time.Time) error {
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("the host %q is not an IP address", host)
	}
	if err := os.MkdirAll(dir, tlsDirMode); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate the CA key: %w", err)
	}
	caSerial, err := serial()
	if err != nil {
		return err
	}
	caTemplate := &x509.Certificate{
		SerialNumber: caSerial, Subject: pkix.Name{CommonName: "dhow updater e2e test CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(tlsLifetime),
		KeyUsage: x509.KeyUsageCertSign, BasicConstraintsValid: true, IsCA: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		return fmt.Errorf("sign the CA certificate: %w", err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		return fmt.Errorf("read back the CA certificate: %w", err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate the server key: %w", err)
	}
	leafSerial, err := serial()
	if err != nil {
		return err
	}
	leaf := &x509.Certificate{
		SerialNumber: leafSerial, Subject: pkix.Name{CommonName: host},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(tlsLifetime),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{ip},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		return fmt.Errorf("sign the server certificate: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		return fmt.Errorf("encode the server key: %w", err)
	}
	for name, kind := range map[string]string{"ca.pem": "CERTIFICATE", "server.pem": "CERTIFICATE", "server.key": "EC PRIVATE KEY"} {
		der := map[string][]byte{"ca.pem": caDER, "server.pem": leafDER, "server.key": keyDER}[name]
		if err := writePEM(filepath.Join(dir, name), kind, der); err != nil {
			return fmt.Errorf("write %s: %w", name, err)
		}
	}
	return nil
}
