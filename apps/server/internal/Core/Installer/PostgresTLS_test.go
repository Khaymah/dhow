package installer

import (
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/pem"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	engine "github.com/Khaymah/dhow/internal/installer"
)

const rockyInstallAnswers = "mode: native\ndomain: dhow.example.com\ndatabase: {mode: install}\nproxy: {kind: none}\ninstall_packages: true\n"

func tlsBuilder(t *testing.T, f *fakeSys) *Builder {
	t.Helper()
	b := &Builder{Sys: f, Det: Detect(context.Background(), f), A: answers(t, rockyInstallAnswers), M: NewMessages(LangEn), Version: "1.2.3", Exe: f.exe, Sleep: func(time.Duration) {}}
	sslFiles(f, b, defaultSSLFiles+"\n")
	return b
}

func showSSL(d Distro) string { return asPostgres(d, "", "-tA", "-c", showSSLQ).String() }

func sslFiles(f *fakeSys, b *Builder, value string) {
	f.stdout[asPostgres(b.Det.Distro, "", "-tA", "-c", showSSLFilesQ).String()] = value
}

func sslTurnsOnWhenAsked(b *Builder) {
	show := showSSL(b.Det.Distro)
	b.Sys.(*fakeSys).onRun = func(f *fakeSys, c Command) {
		if strings.Contains(string(c.Stdin), "ALTER SYSTEM SET ssl") {
			f.mu.Lock()
			f.stdout[show] = "on\n"
			f.mu.Unlock()
		}
	}
}

func TestTheInstallerTurnsOnTLSInThePostgresClusterItMadeOnDnf(t *testing.T) {
	f := rockyHost()
	b := tlsBuilder(t, f)
	sslTurnsOnWhenAsked(b)
	step := b.postgresTLSStep()
	done, err := step.Done(context.Background())
	require.NoError(t, err)
	assert.False(t, done)
	require.NoError(t, step.Apply(context.Background()))

	dir := PostgresDataDir(b.Det.Distro)
	key, cert := f.files[dir+"/server.key"], f.files[dir+"/server.crt"]
	require.NotNil(t, key)
	require.NotNil(t, cert)
	assert.Equal(t, modePostgresKey, key.mode)
	assert.Equal(t, modePostgresCert, cert.mode)
	assert.Contains(t, strings.Join(f.stdins, ""), "ALTER SYSTEM SET ssl = 'on'", "the setting is changed as the postgres user")
	done, err = step.Done(context.Background())
	require.NoError(t, err)
	assert.True(t, done, "a second run skips the step")
}

func TestTheInstallerKeepsAnExistingPostgresKeyPair(t *testing.T) {
	f := rockyHost()
	b := tlsBuilder(t, f)
	sslTurnsOnWhenAsked(b)
	dir := PostgresDataDir(b.Det.Distro)
	f.put(dir+"/server.crt", "operator certificate", 0o644)
	f.put(dir+"/server.key", "operator key", 0o600)
	require.NoError(t, b.postgresTLSStep().Apply(context.Background()))
	assert.Equal(t, "operator certificate", f.content(dir+"/server.crt"))
	assert.Equal(t, "operator key", f.content(dir+"/server.key"))
}

func TestTheInstallerStopsOnHalfAPostgresKeyPairAndWritesNothing(t *testing.T) {
	f := rockyHost()
	b := tlsBuilder(t, f)
	dir := PostgresDataDir(b.Det.Distro)
	f.put(dir+"/server.crt", "operator certificate", 0o644)
	require.ErrorIs(t, b.postgresTLSStep().Apply(context.Background()), ErrPostgresHalfPair)
	assert.False(t, f.has(dir+"/server.key"))
	assert.NotContains(t, strings.Join(f.stdins, ""), "ALTER SYSTEM", "ssl is not turned on with half a pair")
}

func TestTheInstallerPutsSSLBackAndRemovesItsPairWhenPostgresKeepsSSLOff(t *testing.T) {
	f := rockyHost()
	b := tlsBuilder(t, f)
	step := b.postgresTLSStep()
	require.ErrorIs(t, step.Apply(context.Background()), ErrPostgresSSLOff)
	assert.Contains(t, strings.Join(f.stdins, ""), "ALTER SYSTEM RESET ssl", "a failed reload does not leave ssl on for the next restart")
	require.NoError(t, step.Undo(context.Background()))
	dir := PostgresDataDir(b.Det.Distro)
	assert.False(t, f.has(dir+"/server.key"))
	assert.False(t, f.has(dir+"/server.crt"))
}

func TestTheInstallerKeepsItsPairWhenPuttingSSLBackFails(t *testing.T) {
	f := rockyHost()
	b := tlsBuilder(t, f)
	f.onRun = func(f *fakeSys, c Command) {
		if strings.Contains(string(c.Stdin), "ALTER SYSTEM RESET ssl") {
			f.mu.Lock()
			f.failOnce[c.String()] = true
			f.mu.Unlock()
		}
	}
	step := b.postgresTLSStep()
	err := step.Apply(context.Background())
	require.ErrorIs(t, err, ErrPostgresSSLOff)
	require.ErrorIs(t, err, ErrCommandFailed)
	require.NoError(t, step.Undo(context.Background()))
	assert.True(t, f.has(PostgresDataDir(b.Det.Distro)+"/server.key"), "ssl may still be on, so the key stays")
}

func TestTheInstallerRefusesALinkInPlaceOfThePostgresKey(t *testing.T) {
	f := rockyHost()
	b := tlsBuilder(t, f)
	dir := PostgresDataDir(b.Det.Distro)
	f.put(dir+"/server.key", "", 0o777)
	f.files[dir+"/server.key"].link = true
	require.ErrorIs(t, b.postgresTLSStep().Apply(context.Background()), engine.ErrNotRegular)
	assert.False(t, f.has(dir+"/server.crt"))
	assert.NotContains(t, strings.Join(f.stdins, ""), "ALTER SYSTEM")
}

func TestTheInstallerWritesNoPairWhenTheClusterPointsAtOtherFiles(t *testing.T) {
	f := rockyHost()
	b := tlsBuilder(t, f)
	sslTurnsOnWhenAsked(b)
	sslFiles(f, b, "/etc/pki/tls/certs/db.crt /etc/pki/tls/private/db.key\n")
	require.NoError(t, b.postgresTLSStep().Apply(context.Background()))
	dir := PostgresDataDir(b.Det.Distro)
	assert.False(t, f.has(dir+"/server.key"))
	assert.False(t, f.has(dir+"/server.crt"))
}

func TestOnlyTheDnfPlanTurnsOnPostgresTLS(t *testing.T) {
	title := NewMessages(LangEn).T(KeyStepPostgresTLS)
	for name, host := range map[string]func() *fakeSys{"rocky": rockyHost, "fedora": fedoraHost("44"), "debian": debianHost} {
		t.Run(name, func(t *testing.T) {
			p := build(t, host(), rockyInstallAnswers, nil)
			var found bool
			for _, s := range p.Steps {
				found = found || s.Title == title
			}
			assert.Equal(t, name != "debian", found)
		})
	}
}

func TestTheLoopbackCertificateFitsPostgres(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	certPEM, keyPEM, err := loopbackCertificate(now)
	require.NoError(t, err)
	block, rest := pem.Decode(certPEM)
	require.NotNil(t, block)
	assert.Empty(t, rest)
	cert, err := x509.ParseCertificate(block.Bytes)
	require.NoError(t, err)
	assert.Equal(t, "localhost", cert.Subject.CommonName)
	assert.True(t, cert.IPAddresses[0].Equal(net.IPv4(127, 0, 0, 1)))
	assert.True(t, cert.NotBefore.Before(now))
	assert.True(t, cert.NotAfter.After(now.Add(9*365*24*time.Hour)))
	require.NoError(t, cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature))
	keyBlock, _ := pem.Decode(keyPEM)
	require.NotNil(t, keyBlock)
	assert.Equal(t, "PRIVATE KEY", keyBlock.Type)
	parsed, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	require.NoError(t, err)
	priv, ok := parsed.(*ecdsa.PrivateKey)
	require.True(t, ok)
	assert.True(t, priv.PublicKey.Equal(cert.PublicKey))
	again, _, err := loopbackCertificate(now)
	require.NoError(t, err)
	assert.NotEqual(t, certPEM, again, "every install gets its own key")
}
