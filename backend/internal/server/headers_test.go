package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oscarprdev/compress-it/backend/internal/auth"
	"github.com/oscarprdev/compress-it/backend/internal/compress"
)

func TestSecurityHeaders(t *testing.T) {
	static := t.TempDir()
	if err := os.WriteFile(filepath.Join(static, "app.js"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := auth.NewManager("https://auth.example.com/some/path", "compress-it", nil)
	srv := start(t, New(compress.NewService(fakeCompressor{}), testMaxBytes, static, discard(), m))

	for _, target := range []string{"/api/health", "/api/store", "/api/nothing", "/app.js", "/missing"} {
		h := send(t, http.MethodGet, srv.URL+target, "", nil).header
		for name, want := range map[string]string{
			"X-Content-Type-Options":    "nosniff",
			"Referrer-Policy":           "no-referrer",
			"X-Frame-Options":           "DENY",
			"Strict-Transport-Security": "max-age=31536000",
		} {
			if got := h.Get(name); got != want {
				t.Errorf("%s: %s = %q, want %q", target, name, got, want)
			}
		}
		csp := h.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "script-src 'self';", "frame-ancestors 'none'", "connect-src 'self' https://auth.example.com;"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP %q lacks %q", target, csp, want)
			}
		}
		if strings.Contains(csp, "unsafe") || strings.Contains(csp, "/some/path") {
			t.Errorf("%s: CSP %q", target, csp)
		}
		if api := strings.HasPrefix(target, "/api/"); (h.Get("Cache-Control") == "no-store") != api {
			t.Errorf("%s: Cache-Control = %q", target, h.Get("Cache-Control"))
		}
		if h.Get("Clear-Site-Data") != "" {
			t.Errorf("%s: Clear-Site-Data would delete the user's files", target)
		}
	}
}

func TestContentSecurityPolicyWithoutSignIn(t *testing.T) {
	srv := start(t, newHandler(nil, Limits{}, nil))
	csp := send(t, http.MethodGet, srv.URL+"/api/health", "", nil).header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "connect-src 'self';") {
		t.Fatalf("CSP = %q", csp)
	}
}
