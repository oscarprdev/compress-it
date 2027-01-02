package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/oscarprdev/compress-it/backend/internal/auth"
	"github.com/oscarprdev/compress-it/backend/internal/compress"
	"github.com/oscarprdev/compress-it/backend/internal/storage"
)

var testFormat = compress.Format{ID: "out", Ext: ".out", MIME: "application/octet-stream"}

// fakeCompressor takes any file and writes "done", after running run if set.
type fakeCompressor struct {
	run func(context.Context, compress.Source) error
}

func (fakeCompressor) Supports(compress.Source) bool { return true }
func (fakeCompressor) Formats(compress.Source) []compress.Format {
	return []compress.Format{testFormat}
}
func (c fakeCompressor) Compress(ctx context.Context, src compress.Source, _ compress.Format, dst io.Writer) error {
	if c.run != nil {
		if err := c.run(ctx, src); err != nil {
			return err
		}
	}
	_, err := io.WriteString(dst, "done")
	return err
}

// fakeManager is an Auth Manager that knows an admin and a member who was
// granted bucket:store. Every other token is rejected. It counts the calls.
func fakeManager(t *testing.T) (*auth.Manager, *atomic.Int32) {
	t.Helper()
	calls := new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.Header.Get("Authorization") {
		case "Bearer admin":
			io.WriteString(w, `{"user":{"id":"u1","email":"me@example.com","name":"Me"},"app":{"role":"admin","permissions":["*"]}}`)
		case "Bearer member":
			io.WriteString(w, `{"user":{"id":"u2","email":"ada@example.com","name":"Ada"},"app":{"role":"member","permissions":["bucket:store"]}}`)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(srv.Close)
	return auth.NewManager(srv.URL, "compress-it", srv.Client()), calls
}

const testMaxBytes = 1 << 20

// newHandler has every limit off unless limits says otherwise.
func newHandler(v auth.Verifier, limits Limits, run func(context.Context, compress.Source) error) *Handler {
	service := compress.NewService(fakeCompressor{run: run})
	return New(service, testMaxBytes, "", discard(), v).WithLimits(limits)
}

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func start(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

// reply is a finished response.
type reply struct {
	status int
	header http.Header
	body   string
}

func send(t *testing.T, method, url, token string, body io.Reader, headers ...string) reply {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return reply{res.StatusCode, res.Header, string(data)}
}

func post(t *testing.T, srv *httptest.Server, token, body string, headers ...string) reply {
	t.Helper()
	return send(t, http.MethodPost, srv.URL+"/api/compress?name=a.txt", token, strings.NewReader(body), headers...)
}

func TestCompressIsPublic(t *testing.T) {
	m, _ := fakeManager(t)
	srv := start(t, newHandler(m, Limits{MaxBytes: 512}, nil))

	for _, token := range []string{"", "member", "admin"} {
		if res := post(t, srv, token, "hello"); res.status != http.StatusOK || res.body != "done" {
			t.Fatalf("token %q: %d %s", token, res.status, res.body)
		}
	}
	// A dead session is reported instead of being downgraded to anonymous.
	res := post(t, srv, "expired", "hello")
	if res.status != http.StatusUnauthorized || !strings.Contains(res.body, "session") {
		t.Fatalf("expired token: %d %s, want 401", res.status, res.body)
	}

	health := send(t, http.MethodGet, srv.URL+"/api/health", "", nil)
	for _, want := range []string{`"appId":"compress-it"`, `"anonMaxBytes":512`, `"store":false`} {
		if !strings.Contains(health.body, want) {
			t.Fatalf("health = %s, want %s", health.body, want)
		}
	}
	if strings.Contains(health.body, "demo") {
		t.Fatalf("health = %s, want no demo", health.body)
	}
}

func TestNoSignInWithoutAuthManager(t *testing.T) {
	srv := start(t, newHandler(nil, Limits{}, nil))

	health := send(t, http.MethodGet, srv.URL+"/api/health", "", nil)
	if !strings.Contains(health.body, `"auth":null`) {
		t.Fatalf("health = %s, want auth null", health.body)
	}
	if res := post(t, srv, "", "hello"); res.status != http.StatusOK {
		t.Fatalf("open server answered %d", res.status)
	}
}

func TestDemoLoginIsGone(t *testing.T) {
	m, _ := fakeManager(t)
	srv := start(t, newHandler(m, Limits{}, nil))

	if res := send(t, http.MethodPost, srv.URL+"/api/demo-login", "", nil); res.status != http.StatusNotFound {
		t.Fatalf("demo login: %d, want 404", res.status)
	}
}

// recordingStore is a Store that keeps what it is given, or fails with err.
type recordingStore struct {
	got map[string]string
	err error
}

func (s *recordingStore) Available() bool { return true }

func (s *recordingStore) Put(_ context.Context, name, _ string, _ int64, body io.Reader) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	data, _ := io.ReadAll(body)
	s.got[name] = string(data)
	return "compress-it/" + name, nil
}

func TestSaveToBucketIsAdminOnly(t *testing.T) {
	m, _ := fakeManager(t)
	store := &recordingStore{got: map[string]string{}}
	srv := start(t, newHandler(m, Limits{MaxBytes: 2}, nil).WithStore(store))

	put := func(srv *httptest.Server, token string) reply {
		t.Helper()
		return send(t, http.MethodPut, srv.URL+"/api/store?name=a.webp", token, strings.NewReader("bytes"))
	}

	for token, want := range map[string]int{"": 401, "expired": 401, "member": 403} {
		if res := put(srv, token); res.status != want {
			t.Fatalf("token %q: %d, want %d", token, res.status, want)
		}
	}
	if len(store.got) != 0 {
		t.Fatalf("saved without being admin: %v", store.got)
	}
	// The anonymous size limit (2 bytes here) does not apply to the admin.
	res := put(srv, "admin")
	if res.status != http.StatusOK || !strings.Contains(res.body, `"key":"compress-it/a.webp"`) || store.got["a.webp"] != "bytes" {
		t.Fatalf("admin: %d %s, stored %v", res.status, res.body, store.got)
	}

	// A name that is taken answers 409.
	store.err = storage.ErrExists
	if res := put(srv, "admin"); res.status != http.StatusConflict {
		t.Fatalf("name taken: %d, want 409", res.status)
	}
	if health := send(t, http.MethodGet, srv.URL+"/api/health", "", nil); !strings.Contains(health.body, `"store":true`) {
		t.Fatalf("health = %s, want store true", health.body)
	}

	// Without a bucket, even an admin gets 404.
	none := start(t, newHandler(m, Limits{}, nil))
	if res := put(none, "admin"); res.status != http.StatusNotFound {
		t.Fatalf("no bucket: %d, want 404", res.status)
	}
}

// changingManager is an Auth Manager whose answer to every token can be changed.
func changingManager(t *testing.T, answer string) (*auth.Manager, func(status int, body string)) {
	t.Helper()
	type reply struct {
		status int
		body   string
	}
	current := new(atomic.Value)
	current.Store(reply{http.StatusOK, answer})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		a := current.Load().(reply)
		w.WriteHeader(a.status)
		io.WriteString(w, a.body)
	}))
	t.Cleanup(srv.Close)
	return auth.NewManager(srv.URL, "compress-it", srv.Client()), func(status int, body string) {
		current.Store(reply{status, body})
	}
}

const adminAnswer = `{"user":{"id":"u1"},"app":{"role":"admin"}}`

// savesAfter warms the cache with an admin, changes what Auth Manager says and
// expects the next save to answer want without storing anything.
func savesAfter(t *testing.T, status int, body string, want int) {
	t.Helper()
	m, change := changingManager(t, adminAnswer)
	store := &recordingStore{got: map[string]string{}}
	srv := start(t, newHandler(m, Limits{}, nil).WithStore(store))

	if res := post(t, srv, "t", "hi"); res.status != http.StatusOK {
		t.Fatalf("warm up: %d %s", res.status, res.body)
	}
	change(status, body)
	res := send(t, http.MethodPut, srv.URL+"/api/store?name=a.webp", "t", strings.NewReader("x"))
	if res.status != want || len(store.got) != 0 {
		t.Fatalf("save: %d %s, stored %v, want %d and nothing", res.status, res.body, store.got, want)
	}
}

func TestSaveRefusesARevokedAdmin(t *testing.T) {
	savesAfter(t, http.StatusOK, `null`, http.StatusUnauthorized)
}

func TestSaveRefusesADemotedAdmin(t *testing.T) {
	savesAfter(t, http.StatusOK, `{"user":{"id":"u1"},"app":{"role":"member"}}`, http.StatusForbidden)
}
