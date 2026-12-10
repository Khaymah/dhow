package installer

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"strings"
	"time"

	engine "github.com/Khaymah/dhow/internal/installer"
)

const (
	postgresCertName   = "server.crt"
	postgresKeyName    = "server.key"
	postgresCertLife   = 10 * 365 * 24 * time.Hour
	postgresCertCN     = "localhost"
	postgresSSLWait    = 15 * time.Second
	postgresSSLOn      = "on"
	showSSLQ           = "SHOW ssl"
	showSSLFilesQ      = "SELECT current_setting('ssl_cert_file') || ' ' || current_setting('ssl_key_file')"
	defaultSSLFiles    = postgresCertName + " " + postgresKeyName
	turnOnSSLQ         = "ALTER SYSTEM SET ssl = 'on';\nSELECT pg_reload_conf();\n"
	resetSSLQ          = "ALTER SYSTEM RESET ssl;\nSELECT pg_reload_conf();\n"
	postgresSerialBits = 128
)

var (
	modePostgresKey  = FileMode{Perm: 0o600, Owner: postgresUser, Group: postgresUser}
	modePostgresCert = FileMode{Perm: 0o644, Owner: postgresUser, Group: postgresUser}

	ErrPostgresHalfPair = errors.New("only one of server.crt and server.key exists in the PostgreSQL data directory")
	ErrPostgresSSLOff   = errors.New("PostgreSQL did not turn ssl on, so the setting was put back; read the PostgreSQL log for the reason")
)

func (b *Builder) postgresTLSStep() Step {
	d := b.Det.Distro
	dataDir := PostgresDataDir(d)
	certPath, keyPath := dataDir+"/"+postgresCertName, dataDir+"/"+postgresKeyName
	turnOn := asPostgres(d, turnOnSSLQ)
	return Step{
		Title:    b.M.T(KeyStepPostgresTLS),
		Files:    []string{certPath, keyPath, dataDir + "/postgresql.auto.conf"},
		Commands: []string{turnOn.String()},
		Done:     func(ctx context.Context) (bool, error) { return b.postgresSSLOn(ctx), nil },
		Apply: func(ctx context.Context) error {
			if err := b.waitPostgres(ctx); err != nil {
				return err
			}
			if err := b.ensurePostgresPair(ctx, certPath, keyPath); err != nil {
				return err
			}
			if _, err := run(ctx, b.Sys, turnOn); err != nil {
				return err
			}
			if err := b.waitPostgresSSL(ctx); err != nil {
				_, resetErr := run(ctx, b.Sys, asPostgres(d, resetSSLQ))
				if resetErr != nil {
					b.wrotePostgresPair = nil
				}
				return errors.Join(err, resetErr)
			}
			return nil
		},
		Undo: func(context.Context) error {
			var errs []error
			for _, p := range b.wrotePostgresPair {
				errs = append(errs, b.Sys.Remove(p))
			}
			b.wrotePostgresPair = nil
			return errors.Join(errs...)
		},
	}
}

func (b *Builder) postgresSSLOn(ctx context.Context) bool {
	out, err := b.Sys.Run(ctx, asPostgres(b.Det.Distro, "", "-tA", "-c", showSSLQ))
	return err == nil && strings.TrimSpace(string(out.Stdout)) == postgresSSLOn
}

func (b *Builder) waitPostgresSSL(ctx context.Context) error {
	deadline := b.Sys.Now().Add(postgresSSLWait)
	for !b.postgresSSLOn(ctx) {
		if !b.Sys.Now().Before(deadline) {
			return ErrPostgresSSLOff
		}
		b.sleep(time.Second)
	}
	return nil
}

func (b *Builder) ensurePostgresPair(ctx context.Context, certPath, keyPath string) error {
	out, err := run(ctx, b.Sys, asPostgres(b.Det.Distro, "", "-tA", "-c", showSSLFilesQ))
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(out.Stdout)) != defaultSSLFiles {
		return nil
	}
	haveCert, err := b.regularFile(certPath)
	if err != nil {
		return err
	}
	haveKey, err := b.regularFile(keyPath)
	if err != nil {
		return err
	}
	if haveCert && haveKey {
		return nil
	}
	if haveCert || haveKey {
		return ErrPostgresHalfPair
	}
	cert, key, err := loopbackCertificate(b.Sys.Now())
	if err != nil {
		return err
	}
	if err := b.Sys.WriteFile(keyPath, key, modePostgresKey); err != nil {
		return err
	}
	b.wrotePostgresPair = append(b.wrotePostgresPair, keyPath)
	if err := b.Sys.WriteFile(certPath, cert, modePostgresCert); err != nil {
		return err
	}
	b.wrotePostgresPair = append(b.wrotePostgresPair, certPath)
	return nil
}

func (b *Builder) regularFile(path string) (bool, error) {
	info, err := b.Sys.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode.IsRegular() {
		return false, fmt.Errorf("%s %w", path, engine.ErrNotRegular)
	}
	return true, nil
}

func loopbackCertificate(now time.Time) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("make the PostgreSQL key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), postgresSerialBits))
	if err != nil {
		return nil, nil, fmt.Errorf("make the certificate serial: %w", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: postgresCertCN},
		DNSNames:     []string{postgresCertCN},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(postgresCertLife),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("sign the PostgreSQL certificate: %w", err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, fmt.Errorf("encode the PostgreSQL key: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}), nil
}
