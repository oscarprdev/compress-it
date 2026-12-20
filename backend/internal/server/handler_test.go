package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/oscarprdev/compress-it/backend/internal/auth"
	"github.com/oscarprdev/compress-it/backend/internal/compress"
)

func newTestServer(t *testing.T, v auth.Verifier) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(New(compress.NewService(), 1<<20, "", log, v))
	t.Cleanup(srv.Close)
	return srv
}

func TestCompressNeedsSignIn(t *testing.T) {
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer live" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"user":{"id":"u1","email":"ada@example.com","name":"Ada"},"app":null}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer manager.Close()
	srv := newTestServer(t, auth.NewManager(manager.URL, "compress-it", manager.Client()))

	post := func(token string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/compress?name=a.txt", strings.NewReader("hello"))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}

	if res := post(""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: %d, want 401", res.StatusCode)
	}
	if res := post("expired"); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired token: %d, want 401", res.StatusCode)
	}
	// A live token gets past the sign-in check; the empty service then has
	// nothing to compress with, which is not an authorization error.
	if res := post("live"); res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusBadGateway {
		t.Fatalf("live token: %d, want it accepted", res.StatusCode)
	}

	res, err := http.Get(srv.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), `"appId":"compress-it"`) {
		t.Fatalf("health = %d %s, want the sign-in settings", res.StatusCode, body)
	}
}

func TestCompressIsOpenWithoutAuthManager(t *testing.T) {
	srv := newTestServer(t, nil)

	res, err := http.Get(srv.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(body), `"auth":null`) {
		t.Fatalf("health = %s, want auth null", body)
	}

	post, err := http.Post(srv.URL+"/api/compress?name=a.txt", "text/plain", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	defer post.Body.Close()
	if post.StatusCode == http.StatusUnauthorized {
		t.Fatalf("open server answered 401")
	}
}

func TestDemoLogin(t *testing.T) {
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("set-auth-token", "demo-token")
	}))
	defer manager.Close()
	m := auth.NewManager(manager.URL, "compress-it", manager.Client())

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	with := httptest.NewServer(New(compress.NewService(), 1<<20, "", log, m).WithDemo(auth.NewDemoAccount(m, "demo@example.com", "pw")))
	defer with.Close()
	res, err := http.Post(with.URL+"/api/demo-login", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), `"token":"demo-token"`) {
		t.Fatalf("demo login = %d %s", res.StatusCode, body)
	}
	health, err := http.Get(with.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer health.Body.Close()
	hb, _ := io.ReadAll(health.Body)
	if !strings.Contains(string(hb), `"demo":true`) {
		t.Fatalf("health = %s, want demo true", hb)
	}

	without := newTestServer(t, m)
	res2, err := http.Post(without.URL+"/api/demo-login", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res2.Body.Close()
	if res2.StatusCode != http.StatusNotFound {
		t.Fatalf("no demo configured: %d, want 404", res2.StatusCode)
	}
}
