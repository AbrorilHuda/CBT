package httpapi

import (
	"fmt"
	"net"
	"net/http"
	"strings"
)

const CSRFHeaderName = "X-CAT-Client"

// CIDRAllowlist checks whether a client IP is allowed to access admin/proktor/panel endpoints.
type CIDRAllowlist struct {
	nets []*net.IPNet
}

// ParseAdminCIDRs parses a comma-separated list of CIDRs or bare IPs.
// When raw is empty, it defaults to localhost (127.0.0.1/32, ::1/128) plus all detected LAN IPs of the host laptop.
func ParseAdminCIDRs(raw string) (*CIDRAllowlist, error) {
	var tokens []string
	if strings.TrimSpace(raw) == "" {
		tokens = append(tokens, "127.0.0.1/32", "::1/128")
		for _, ip := range DetectLANIPs() {
			tokens = append(tokens, ip+"/32")
		}
	} else {
		for _, part := range strings.Split(raw, ",") {
			p := strings.TrimSpace(part)
			if p != "" {
				tokens = append(tokens, p)
			}
		}
	}

	var nets []*net.IPNet
	for _, tok := range tokens {
		if !strings.Contains(tok, "/") {
			ip := net.ParseIP(tok)
			if ip == nil {
				return nil, fmt.Errorf("invalid IP/CIDR %q", tok)
			}
			bits := 128
			if ip.To4() != nil {
				bits = 32
				ip = ip.To4()
			}
			nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, ipNet, err := net.ParseCIDR(tok)
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q: %w", tok, err)
		}
		nets = append(nets, ipNet)
	}
	return &CIDRAllowlist{nets: nets}, nil
}

func (a *CIDRAllowlist) Allows(remoteAddr string) bool {
	if a == nil || len(a.nets) == 0 {
		return true
	}
	ipStr := remoteIP(remoteAddr)
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	for _, n := range a.nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *Server) requireAdminCIDR(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.adminCIDRs != nil && !s.adminCIDRs.Allows(r.RemoteAddr) {
			writeErrorCode(w, http.StatusForbidden, "admin_cidr_denied", "akses panel/admin hanya diizinkan dari alamat yang terdaftar")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// withCSRFProtection rejects state-changing requests (POST/PUT/PATCH/DELETE) to /api/*
// that lack the custom X-CAT-Client header, preventing cross-site form/fetch CSRF attacks
// in tandem with SameSite=Strict session cookies.
func (s *Server) withCSRFProtection(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.disableCSRF && strings.HasPrefix(r.URL.Path, "/api/") {
			switch r.Method {
			case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
				if strings.TrimSpace(r.Header.Get(CSRFHeaderName)) == "" {
					writeErrorCode(w, http.StatusForbidden, "csrf_header_required", "header X-CAT-Client wajib disertakan pada permintaan mutasi")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
