package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

const (
	certLifetime   = 24 * time.Hour
	receiverBody   = 64 << 10
	receiverHeader = 10 * time.Second
)

type authority struct {
	CAFile string
	IP     netip.Addr
	Cert   tls.Certificate
	Pool   *x509.CertPool
}

func localIPv4() (netip.Addr, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return netip.Addr{}, err
	}
	for _, a := range addrs {
		prefix, err := netip.ParsePrefix(a.String())
		if err != nil {
			continue
		}
		ip := prefix.Addr()
		if ip.Is4() && ip.IsGlobalUnicast() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
			return ip, nil
		}
	}
	return netip.Addr{}, errors.New("this machine has no IPv4 address outside loopback")
}

func writeAuthority(dir string, ip netip.Addr) (*authority, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	caTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "dhow load test CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(certLifetime),
		KeyUsage: x509.KeyUsageCertSign, BasicConstraintsValid: true, IsCA: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, err
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		return nil, err
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "receiver"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(certLifetime),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip.IsValid() {
		leafTemplate.IPAddresses = []net.IP{net.IP(ip.AsSlice())}
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, ca, &leafKey.PublicKey, caKey)
	if err != nil {
		return nil, err
	}
	caPath := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0o600); err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	return &authority{
		CAFile: caPath, IP: ip, Pool: pool,
		Cert: tls.Certificate{Certificate: [][]byte{leafDER}, PrivateKey: leafKey},
	}, nil
}

type receiverStats struct {
	Hits, OK, Failed, Peak atomic.Int64
	inflight               atomic.Int64
}

type receiver struct {
	srv     *http.Server
	ln      net.Listener
	delay   time.Duration
	stats   map[string]*receiverStats
	Address string
}

func startReceiver(ctx context.Context, a *authority, delay time.Duration, paths ...string) (*receiver, error) {
	if !a.IP.IsValid() {
		return nil, errors.New("no address for the receiver")
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort(a.IP.String(), "0"))
	if err != nil {
		return nil, err
	}
	r := &receiver{ln: ln, delay: delay, stats: map[string]*receiverStats{}, Address: ln.Addr().String()}
	mux := http.NewServeMux()
	for _, p := range paths {
		st := &receiverStats{}
		r.stats[p] = st
		mux.HandleFunc("POST "+p, r.handler(p, st))
	}
	r.srv = &http.Server{
		Handler: mux, ReadHeaderTimeout: receiverHeader,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{a.Cert}, MinVersion: tls.VersionTLS12},
	}
	go func() { _ = r.srv.ServeTLS(ln, "", "") }()
	return r, nil
}

func (r *receiver) handler(path string, st *receiverStats) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		st.Hits.Add(1)
		now := st.inflight.Add(1)
		defer st.inflight.Add(-1)
		for {
			peak := st.Peak.Load()
			if now <= peak || st.Peak.CompareAndSwap(peak, now) {
				break
			}
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(req.Body, receiverBody))
		switch {
		case strings.HasPrefix(path, "/fail"):
			st.Failed.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		case strings.HasPrefix(path, "/slow"):
			select {
			case <-time.After(r.delay):
			case <-req.Context().Done():
				return
			}
			st.OK.Add(1)
			w.WriteHeader(http.StatusOK)
		default:
			st.OK.Add(1)
			w.WriteHeader(http.StatusOK)
		}
	}
}

func (r *receiver) Stats(path string) *receiverStats { return r.stats[path] }

func (r *receiver) URL(path string) string { return "https://" + r.Address + path }

func (r *receiver) Close(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if err := r.srv.Shutdown(ctx); err != nil {
		_ = r.srv.Close()
	}
}
