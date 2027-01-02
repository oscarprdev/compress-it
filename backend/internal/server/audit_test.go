package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/oscarprdev/compress-it/backend/internal/auth"
	"github.com/oscarprdev/compress-it/backend/internal/compress"
	"github.com/oscarprdev/compress-it/backend/internal/storage"
)

// audited serves one request with a handler that logs to a buffer.
func audited(v auth.Verifier, limits Limits, store storage.Store) (call func(method, target, token string) int, log *bytes.Buffer) {
	log = new(bytes.Buffer)
	h := New(compress.NewService(fakeCompressor{}), testMaxBytes, "", slog.New(slog.NewTextHandler(log, nil)), v).
		WithLimits(limits).WithStore(store)
	return func(method, target, token string) int {
		r := httptest.NewRequest(method, target, strings.NewReader("x"))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}, log
}

func wantLogged(t *testing.T, log *bytes.Buffer, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(log.String(), part) {
			t.Errorf("log lacks %q:\n%s", part, log)
		}
	}
}

func wantAbsent(t *testing.T, log *bytes.Buffer, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if strings.Contains(log.String(), part) {
			t.Errorf("log has %q:\n%s", part, log)
		}
	}
}

func TestDeniedSavesAreAudited(t *testing.T) {
	m, _ := fakeManager(t)
	call, log := audited(m, Limits{}, &recordingStore{got: map[string]string{}})
	const target = "/api/store?name=payslip.pdf"

	call(http.MethodPut, target, "")
	wantLogged(t, log, "event=auth.denied", "reason=no_session", "client=192.0.2.1")
	log.Reset()
	call(http.MethodPut, target, "s3cret-token")
	wantLogged(t, log, "event=auth.denied", "reason=rejected_token", "client=192.0.2.1")
	wantAbsent(t, log, "s3cret-token", "payslip")
	log.Reset()
	call(http.MethodPut, target, "member")
	wantLogged(t, log, "event=auth.denied", "reason=not_admin", "userId=u2")
	wantAbsent(t, log, "ada@example.com", "Bearer", "payslip")
}

func TestBucketSavesAreAudited(t *testing.T) {
	m, _ := fakeManager(t)
	store := &recordingStore{got: map[string]string{}}
	call, log := audited(m, Limits{}, store)

	call(http.MethodPut, "/api/store?name=payslip.pdf", "admin")
	wantLogged(t, log, "event=bucket.save", "outcome=ok", "userId=u1")
	// Addresses are only kept for denials.
	wantAbsent(t, log, "client=", "payslip", "me@example.com")
	log.Reset()
	store.err = storage.ErrExists
	call(http.MethodPut, "/api/store?name=payslip.pdf", "admin")
	wantLogged(t, log, "event=bucket.save", "outcome=failed", "reason=name_taken")
}

func TestThrottledSignInsAreAuditedOncePerClient(t *testing.T) {
	m, _ := fakeManager(t)
	call, log := audited(m, Limits{PerMinute: 1}, storage.None{})

	for i := 0; i < 5; i++ {
		call(http.MethodPost, "/api/compress", "junk")
	}
	if got := strings.Count(log.String(), "reason=too_many_failures"); got != 1 {
		t.Fatalf("429 logged %d times, want 1:\n%s", got, log)
	}
}

func TestOutagesAreAuditedButAnonymousUseIsNot(t *testing.T) {
	m, change := changingManager(t, adminAnswer)
	change(http.StatusInternalServerError, "")
	call, log := audited(m, Limits{}, storage.None{})

	call(http.MethodPost, "/api/compress?name=a.txt", "")
	if log.Len() != 0 {
		t.Fatalf("anonymous compression was logged:\n%s", log)
	}
	call(http.MethodPost, "/api/compress?name=a.txt", "t")
	wantLogged(t, log, "event=auth.unavailable", "outcome=error")
}

// Errors from the bucket and the compressor must not carry the user's file name.
func TestFileNamesStayOutOfTheLog(t *testing.T) {
	m, _ := fakeManager(t)
	rejecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"code":"BROKEN","message":"cannot write ` + r.URL.Path + `"}}`))
	}))
	defer rejecting.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()

	for _, url := range []string{rejecting.URL, gone.URL} {
		call, log := audited(m, Limits{}, storage.NewBucket(storage.BucketConfig{URL: url, APIKey: "k"}, nil))
		if code := call(http.MethodPut, "/api/store?name=payslip.pdf", "admin"); code != http.StatusBadGateway {
			t.Fatalf("save: %d, want 502", code)
		}
		wantLogged(t, log, "save to bucket")
		wantAbsent(t, log, "payslip")
	}

	log := new(bytes.Buffer)
	broken := fakeCompressor{run: func(context.Context, compress.Source) error { return errors.New("broken") }}
	h := New(compress.NewService(broken), testMaxBytes, "", slog.New(slog.NewTextHandler(log, nil)), nil)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/compress?name=payslip.pdf", strings.NewReader("x")))
	wantLogged(t, log, "msg=compress ")
	wantAbsent(t, log, "payslip")
}
