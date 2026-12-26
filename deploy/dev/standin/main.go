// Command standin plays the part of Tailscale Serve in Shelf's development
// stack. It serves HTTPS on localhost and signs in every request it gets as
// STANDIN_LOGIN, so it must never reach a release: it is its own module, and
// deploy/ci/check-release-exclusion.sh proves the release build holds none of
// it.
//
// The header handling copies ipn/ipnlocal/serve.go at Tailscale v1.106.6. See
// the stand-in ADR (decision-record-dev-identity-stand-in).
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"math/big"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// marker is printed at every start. The release checks look for it, the module
// path and "STANDIN_" in the release binary.
const marker = "SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION"

func main() {
	if err := run(context.Background(), os.Stdout, os.Getenv, net.InterfaceAddrs, nil); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "stand-in:", err)
		os.Exit(1)
	}
}

// run reads the settings, then serves until ctx ends. It opens no listener
// unless every setting is good. ready, if not nil, gets the listeners'
// addresses.
func run(ctx context.Context, out io.Writer, getenv func(string) string, addrs func() ([]net.Addr, error), ready func(app, files net.Addr)) error {
	s, err := load(getenv, addrs)
	if err != nil {
		return fmt.Errorf("%w; refusing to start", err)
	}
	return serve(ctx, out, s, ready)
}

// settings are the stand-in's whole configuration. None of it ever comes from
// a request.
type settings struct {
	login, name              string
	bind                     netip.Addr
	appPort, filesPort       uint16
	appBackend, filesBackend string // 127.0.0.2:port
}

func load(getenv func(string) string, addrs func() ([]net.Addr, error)) (settings, error) {
	get := func(key, def string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return def
	}
	s := settings{login: getenv("STANDIN_LOGIN"), name: getenv("STANDIN_NAME")}
	if strings.TrimSpace(s.login) == "" {
		return s, errors.New("STANDIN_LOGIN is empty")
	}
	// An invalid value would reach Shelf as an empty header.
	if !utf8.ValidString(s.login) {
		return s, errors.New("STANDIN_LOGIN is not valid UTF-8")
	}
	if !utf8.ValidString(s.name) {
		return s, errors.New("STANDIN_NAME is not valid UTF-8")
	}

	var err error
	if s.bind, err = bindAddr(getenv("STANDIN_BIND"), addrs); err != nil {
		return s, err
	}
	if s.appPort, err = port("STANDIN_APP_PORT", get("STANDIN_APP_PORT", "443")); err != nil {
		return s, err
	}
	if s.filesPort, err = port("STANDIN_FILES_PORT", get("STANDIN_FILES_PORT", "8443")); err != nil {
		return s, err
	}
	if s.appPort == s.filesPort {
		return s, errors.New("STANDIN_APP_PORT and STANDIN_FILES_PORT are the same")
	}
	if s.appBackend, err = backend("STANDIN_APP_BACKEND", get("STANDIN_APP_BACKEND", "127.0.0.2:8080")); err != nil {
		return s, err
	}
	if s.filesBackend, err = backend("STANDIN_FILES_BACKEND", get("STANDIN_FILES_BACKEND", "127.0.0.2:8443")); err != nil {
		return s, err
	}
	return s, nil
}

func port(key, v string) (uint16, error) {
	n, err := strconv.ParseUint(v, 10, 16)
	if err != nil || n == 0 {
		return 0, fmt.Errorf("%s is not a port from 1 to 65535", key)
	}
	return uint16(n), nil
}

// backend checks a host:port. Only 127.0.0.2, where Shelf listens, is allowed.
// A connection to it comes from 127.0.0.1, so Shelf sees a peer in
// trusted_proxies, as it does with Serve (INV-10).
func backend(key, v string) (string, error) {
	host, p, err := net.SplitHostPort(v)
	if err != nil {
		return "", fmt.Errorf("%s is not host:port", key)
	}
	if host != "127.0.0.2" {
		return "", fmt.Errorf("the host in %s is not 127.0.0.2", key)
	}
	if _, err := port("the port in "+key, p); err != nil {
		return "", err
	}
	return v, nil
}

// bindAddr returns the address to listen on: v, or the one non-loopback IPv4
// address if v is empty. Shelf's listeners hold the loopback address, and an
// unspecified address would collide with them.
func bindAddr(v string, addrs func() ([]net.Addr, error)) (netip.Addr, error) {
	if v != "" {
		a, err := netip.ParseAddr(v)
		if err != nil {
			return a, errors.New("STANDIN_BIND is not an IP address")
		}
		if u := a.Unmap(); u.IsLoopback() || u.IsUnspecified() {
			return a, errors.New("STANDIN_BIND is a loopback or unspecified address")
		}
		return a, nil
	}

	all, err := addrs()
	if err != nil {
		return netip.Addr{}, fmt.Errorf("STANDIN_BIND is unset, and the network addresses cannot be read: %w", err)
	}
	var found []netip.Addr
	for _, a := range all {
		p, err := netip.ParsePrefix(a.String())
		if err != nil {
			continue
		}
		if ip := p.Addr().Unmap(); ip.Is4() && !ip.IsLoopback() {
			found = append(found, ip)
		}
	}
	if len(found) != 1 {
		return netip.Addr{}, fmt.Errorf("STANDIN_BIND is unset, and there are %d non-loopback IPv4 addresses, not one: set it", len(found))
	}
	return found[0], nil
}

// serve opens both ports and proxies until ctx ends or a server fails.
func serve(ctx context.Context, out io.Writer, s settings, ready func(app, files net.Addr)) error {
	_, _ = fmt.Fprintln(out, marker)

	cert, err := newCert()
	if err != nil {
		return fmt.Errorf("cannot make the certificate: %w", err)
	}
	var lc net.ListenConfig
	appLn, err := lc.Listen(ctx, "tcp", netip.AddrPortFrom(s.bind, s.appPort).String())
	if err != nil {
		return err
	}
	defer func() { _ = appLn.Close() }()
	filesLn, err := lc.Listen(ctx, "tcp", netip.AddrPortFrom(s.bind, s.filesPort).String())
	if err != nil {
		return err
	}
	defer func() { _ = filesLn.Close() }()

	failed := make(chan error, 2)
	for _, l := range []struct {
		ln      net.Listener
		backend string
	}{{appLn, s.appBackend}, {filesLn, s.filesBackend}} {
		srv := &http.Server{
			Handler:           newProxy(s.login, s.name, l.backend),
			TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
			ReadHeaderTimeout: 10 * time.Second,
		}
		defer func() { _ = srv.Close() }()
		go func() { failed <- srv.ServeTLS(l.ln, "", "") }()
		_, _ = fmt.Fprintf(out, "https on %s to http://%s\n", l.ln.Addr(), l.backend)
	}
	if ready != nil {
		ready(appLn.Addr(), filesLn.Addr())
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-failed:
		return err
	}
}

// identityHeaders are the headers Serve deletes from a client's request.
var identityHeaders = []string{
	"Tailscale-User-Login",
	"Tailscale-User-Name",
	"Tailscale-User-Profile-Pic",
	"Tailscale-Funnel-Request",
	"Tailscale-Headers-Info",
	"Tailscale-App-Capabilities",
}

func newProxy(login, name, backend string) http.Handler {
	target := &url.URL{Scheme: "http", Host: backend}
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host // SetURL cleared it; Serve keeps the client's

			stripClient(r.Out.Header)
			client, _, err := net.SplitHostPort(r.In.RemoteAddr)
			if err != nil {
				client = r.In.RemoteAddr
			}
			r.Out.Header.Set("X-Forwarded-For", client)
			r.Out.Header.Set("X-Forwarded-Host", r.In.Host)
			r.Out.Header.Set("X-Forwarded-Proto", "https")
			r.Out.Header.Set("Tailscale-User-Login", encode(login))
			r.Out.Header.Set("Tailscale-User-Name", encode(name))
			r.Out.Header.Set("Tailscale-Headers-Info", "https://tailscale.com/s/serve-headers")
		},
		// Like Serve's: no proxy from the environment.
		Transport: &http.Transport{MaxIdleConnsPerHost: 20, IdleConnTimeout: 90 * time.Second},
	}
}

// stripClient deletes every identity and forwarding header, reading "_" as
// "-": a backend with CGI-style names would take one for the other.
// ReverseProxy itself removes only Forwarded and X-Forwarded-For, -Host and
// -Proto, in their usual spelling.
func stripClient(h http.Header) {
	for k := range h {
		norm := strings.ToLower(strings.ReplaceAll(k, "_", "-"))
		if norm == "forwarded" || strings.HasPrefix(norm, "x-forwarded-") {
			delete(h, k)
			continue
		}
		for _, name := range identityHeaders {
			if strings.EqualFold(norm, name) {
				delete(h, k)
			}
		}
	}
}

// encode is Serve's encTailscaleHeaderValue: text that is not plain ASCII is
// Q-encoded (RFC 2047).
func encode(v string) string { return mime.QEncoding.Encode("utf-8", v) }

// newCert makes a self-signed certificate for localhost. It lives only in
// memory, so every start has a new one.
func newCert() (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	t := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "localhost", Organization: []string{"Shelf development stand-in"}},
		DNSNames:              []string{"localhost"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(0, 3, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}
