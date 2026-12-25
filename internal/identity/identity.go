// Package identity reads who a request comes from. Tailscale Serve names the
// login and the client's address in headers, which count only when the TCP
// peer is a trusted proxy (INV-10, threat S1).
package identity

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

const (
	loginHeader  = "Tailscale-User-Login"
	clientHeader = "X-Forwarded-For"
)

// Filter removes every identity and forwarding header from a request whose
// peer is not in trusted. It must wrap everything that calls Login or
// SourceIP. It changes the request in place, because reqlog reads the route
// from the request it passed down.
func Filter(trusted []netip.Addr, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := peer(r); !ok || !slices.Contains(trusted, p) {
			for k := range r.Header {
				if fromProxy(k) {
					delete(r.Header, k)
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// fromProxy reports whether only a proxy may set the header. "_" counts as
// "-", so no spelling gets through.
func fromProxy(header string) bool {
	h := strings.ToLower(strings.ReplaceAll(header, "_", "-"))
	return h == "forwarded" || strings.HasPrefix(h, "x-forwarded-") || strings.HasPrefix(h, "tailscale-")
}

// peer is the address at the other end of the connection.
func peer(r *http.Request) (netip.Addr, bool) {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	return ap.Addr().Unmap(), true
}

// Login returns the login the proxy named. It is false unless there is exactly
// one value, of printable ASCII with no spaces around it: Serve encodes every
// other login (RFC 2047). The value is not decoded, so two logins can never
// become one.
func Login(r *http.Request) (string, bool) {
	v := r.Header.Values(loginHeader)
	if len(v) != 1 || v[0] == "" || strings.TrimSpace(v[0]) != v[0] {
		return "", false
	}
	for i := range len(v[0]) {
		if c := v[0][i]; c < ' ' || c > '~' {
			return "", false
		}
	}
	return v[0], true
}

// SourceIP returns the client's address: the last one in X-Forwarded-For,
// which is the one the proxy itself saw, or else the peer.
func SourceIP(r *http.Request) string {
	if v := r.Header.Values(clientHeader); len(v) > 0 {
		last := v[len(v)-1]
		last = last[strings.LastIndex(last, ",")+1:]
		if a, err := netip.ParseAddr(strings.TrimSpace(last)); err == nil {
			return a.Unmap().WithZone("").String()
		}
	}
	if p, ok := peer(r); ok {
		return p.WithZone("").String()
	}
	return ""
}
