package server

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/oscarprdev/compress-it/backend/internal/auth"
)

// contentSecurityPolicy lets the page load only its own files and talk only to
// this server and, when there is a sign-in, to Auth Manager. blob: images are
// the previews.
func contentSecurityPolicy(cfg *auth.Config) string {
	connect := "'self'"
	if cfg != nil {
		if u, err := url.Parse(cfg.URL); err == nil && u.Host != "" {
			connect += " " + u.Scheme + "://" + u.Host
		}
	}
	return strings.Join([]string{
		"default-src 'self'",
		"script-src 'self'",
		"style-src 'self'",
		"img-src 'self' blob: data:",
		"font-src 'self'",
		"connect-src " + connect,
		"object-src 'none'",
		"base-uri 'none'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	}, "; ")
}

// securityHeaders goes on every response. Browsers ignore HSTS over plain
// http, so sending it is safe locally too.
func (h *Handler) securityHeaders(w http.ResponseWriter, r *http.Request) {
	hdr := w.Header()
	hdr.Set("Content-Security-Policy", h.csp)
	hdr.Set("X-Content-Type-Options", "nosniff")
	hdr.Set("Referrer-Policy", "no-referrer")
	hdr.Set("X-Frame-Options", "DENY")
	hdr.Set("Strict-Transport-Security", "max-age=31536000")
	if strings.HasPrefix(r.URL.Path, "/api/") {
		hdr.Set("Cache-Control", "no-store")
	}
}
