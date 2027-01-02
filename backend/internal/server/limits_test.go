package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/oscarprdev/compress-it/backend/internal/compress"
)

func TestAnonymousSizeLimit(t *testing.T) {
	m, _ := fakeManager(t)
	srv := start(t, newHandler(m, Limits{MaxBytes: 8}, nil))
	big := strings.Repeat("x", 9)

	for _, token := range []string{"", "member"} {
		res := post(t, srv, token, big)
		if res.status != http.StatusRequestEntityTooLarge || !strings.Contains(res.body, "too large") {
			t.Fatalf("token %q: %d %s, want 413", token, res.status, res.body)
		}
	}
	// Without a Content-Length the limit is found while reading.
	res := send(t, http.MethodPost, srv.URL+"/api/compress?name=a.txt", "", io.MultiReader(strings.NewReader(big)))
	if res.status != http.StatusRequestEntityTooLarge {
		t.Fatalf("chunked: %d, want 413", res.status)
	}
	if res := post(t, srv, "", big[:8]); res.status != http.StatusOK {
		t.Fatalf("at the limit: %d", res.status)
	}
	if res := post(t, srv, "admin", big); res.status != http.StatusOK {
		t.Fatalf("admin: %d %s", res.status, res.body)
	}
}

func TestRateLimitPerClient(t *testing.T) {
	m, _ := fakeManager(t)
	srv := start(t, newHandler(m, Limits{PerMinute: 2}, nil))

	for i := 0; i < 2; i++ {
		if res := post(t, srv, "", "hi"); res.status != http.StatusOK {
			t.Fatalf("request %d: %d", i+1, res.status)
		}
	}
	res := post(t, srv, "", "hi")
	if res.status != http.StatusTooManyRequests || res.header.Get("Retry-After") == "" || !strings.Contains(res.body, "error") {
		t.Fatalf("third: %d %s, Retry-After %q", res.status, res.body, res.header.Get("Retry-After"))
	}
	// A signed-in user who isn't the admin is limited like anyone.
	if res := post(t, srv, "member", "hi"); res.status != http.StatusTooManyRequests {
		t.Fatalf("member: %d, want 429", res.status)
	}
	// A forwarded address is ignored until a header is trusted.
	if res := post(t, srv, "", "hi", "X-Real-IP", "203.0.113.9"); res.status != http.StatusTooManyRequests {
		t.Fatalf("spoofed header: %d, want 429", res.status)
	}
	for i := 0; i < 5; i++ {
		if res := post(t, srv, "admin", "hi"); res.status != http.StatusOK {
			t.Fatalf("admin request %d: %d %s", i+1, res.status, res.body)
		}
	}
}

func TestRateLimitTrustsOnlyTheConfiguredHeader(t *testing.T) {
	srv := start(t, newHandler(nil, Limits{PerMinute: 1, ClientIPHeader: "X-Forwarded-For"}, nil))
	from := func(header string) int {
		t.Helper()
		return post(t, srv, "", "hi", "X-Forwarded-For", header).status
	}

	if got := from("198.51.100.1"); got != http.StatusOK {
		t.Fatalf("first client: %d", got)
	}
	if got := from("198.51.100.2"); got != http.StatusOK {
		t.Fatalf("second client: %d", got)
	}
	// The proxy appends the real address last: earlier entries are the client's say.
	if got := from("203.0.113.7, 198.51.100.1"); got != http.StatusTooManyRequests {
		t.Fatalf("spoofed list: %d, want 429", got)
	}
	// One IPv6 client owns a whole /64.
	if got := from("2001:db8::1"); got != http.StatusOK {
		t.Fatalf("ipv6: %d", got)
	}
	if got := from("2001:db8::2"); got != http.StatusTooManyRequests {
		t.Fatalf("same /64: %d, want 429", got)
	}
}

func TestRateLimiterRefills(t *testing.T) {
	now := time.Now()
	l := newRateLimiter(2)
	l.now = func() time.Time { return now }

	l.take("a")
	l.take("a")
	ok, wait := l.take("a")
	if ok || wait <= 0 || wait > 30*time.Second {
		t.Fatalf("take = %v %v, want refused for up to 30s", ok, wait)
	}
	now = now.Add(30 * time.Second)
	if ok, _ := l.take("a"); !ok {
		t.Fatal("not refilled after 30s")
	}
}

func TestBadTokensStopReachingAuthManager(t *testing.T) {
	m, calls := fakeManager(t)
	srv := start(t, newHandler(m, Limits{PerMinute: 3}, nil))

	for i := 0; i < 10; i++ {
		res := post(t, srv, fmt.Sprintf("junk-%d", i), "hi")
		want := http.StatusUnauthorized
		if i >= 3 {
			want = http.StatusTooManyRequests
		}
		if res.status != want {
			t.Fatalf("token %d: %d, want %d", i, res.status, want)
		}
	}
	save := send(t, http.MethodPut, srv.URL+"/api/store?name=a", "junk-store", strings.NewReader("x"))
	if save.status != http.StatusTooManyRequests {
		t.Fatalf("store: %d, want 429", save.status)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("Auth Manager was asked %d times, want 3", got)
	}
}

// blocker is a compression that waits to be let go.
type blocker struct{ started, release chan struct{} }

func newBlocker() blocker { return blocker{make(chan struct{}, 10), make(chan struct{})} }

// run blocks on files whose content is "slow".
func (b blocker) run(_ context.Context, src compress.Source) error {
	if data, _ := os.ReadFile(src.Path); string(data) == "slow" {
		b.started <- struct{}{}
		<-b.release
	}
	return nil
}

// background posts a slow file and returns where its status will arrive.
func background(srv *httptest.Server, token string) <-chan int {
	done := make(chan int, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/compress?name=a.txt", strings.NewReader("slow"))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			done <- 0
			return
		}
		res.Body.Close()
		done <- res.StatusCode
	}()
	return done
}

func await[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out")
		panic("unreachable")
	}
}

func TestBusyServerAnswers503ButNotToTheAdmin(t *testing.T) {
	m, _ := fakeManager(t)
	b := newBlocker()
	srv := start(t, newHandler(m, Limits{Jobs: 1, JobWait: 50 * time.Millisecond}, b.run))

	first := background(srv, "")
	await(t, b.started)

	res := post(t, srv, "", "hi")
	if res.status != http.StatusServiceUnavailable || res.header.Get("Retry-After") == "" || !strings.Contains(res.body, "busy") {
		t.Fatalf("busy: %d %s", res.status, res.body)
	}
	if res := post(t, srv, "admin", "hi"); res.status != http.StatusOK {
		t.Fatalf("admin while busy: %d %s", res.status, res.body)
	}
	close(b.release)
	if got := await(t, first); got != http.StatusOK {
		t.Fatalf("first: %d", got)
	}
}

func TestRequestsWaitForAFreeSlot(t *testing.T) {
	b := newBlocker()
	srv := start(t, newHandler(nil, Limits{Jobs: 1, JobWait: 5 * time.Second}, b.run))

	first := background(srv, "")
	await(t, b.started)
	second := background(srv, "")

	select {
	case <-b.started:
		t.Fatal("two jobs ran at once")
	case <-time.After(100 * time.Millisecond):
	}
	close(b.release)
	if a, z := await(t, first), await(t, second); a != http.StatusOK || z != http.StatusOK {
		t.Fatalf("statuses %d %d", a, z)
	}
}

func TestSlowJobsAreStopped(t *testing.T) {
	m, _ := fakeManager(t)
	srv := start(t, newHandler(m, Limits{JobTimeout: 50 * time.Millisecond}, func(ctx context.Context, src compress.Source) error {
		if _, limited := ctx.Deadline(); !limited {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("killed")
		case <-time.After(5 * time.Second):
			return nil
		}
	}))

	res := post(t, srv, "", "hi")
	if res.status != http.StatusUnprocessableEntity || !strings.Contains(res.body, "took too long") {
		t.Fatalf("anonymous: %d %s", res.status, res.body)
	}
	if res := post(t, srv, "admin", "hi"); res.status != http.StatusOK {
		t.Fatalf("admin: %d %s", res.status, res.body)
	}
}

func TestPixelCapIsForAnonymousCallers(t *testing.T) {
	m, _ := fakeManager(t)
	srv := start(t, newHandler(m, Limits{MaxPixels: 2_000_000}, func(_ context.Context, src compress.Source) error {
		if src.MaxPixels > 0 {
			return compress.ErrTooManyPixels
		}
		return nil
	}))

	res := post(t, srv, "", "hi")
	if res.status != http.StatusRequestEntityTooLarge || !strings.Contains(res.body, "2 megapixels") {
		t.Fatalf("anonymous: %d %s", res.status, res.body)
	}
	if res := post(t, srv, "admin", "hi"); res.status != http.StatusOK {
		t.Fatalf("admin: %d %s", res.status, res.body)
	}
}

func TestUploadsAreDeleted(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	fail := errors.New("broken")
	srv := start(t, newHandler(nil, DefaultLimits(), func(_ context.Context, src compress.Source) error {
		if src.Name == "bad.txt" {
			return fail
		}
		return nil
	}))

	for _, name := range []string{"good.txt", "bad.txt"} {
		send(t, http.MethodPost, srv.URL+"/api/compress?name="+name, "", strings.NewReader("hello"))
	}
	srv.Close() // waits for the handlers to return
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// A browser still sending a big file only shows the answer if the body is read.
func TestRefusedUploadsAreRead(t *testing.T) {
	h := newHandler(nil, Limits{PerMinute: 1}, nil)
	body := strings.NewReader(strings.Repeat("x", 500_000))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/compress", strings.NewReader("hi")))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/compress", body))
	if rec.Code != http.StatusTooManyRequests || body.Len() != 0 {
		t.Fatalf("code %d, %d bytes unread", rec.Code, body.Len())
	}
}

func TestStalledUploadTimesOut(t *testing.T) {
	srv := start(t, newHandler(nil, Limits{TransferTimeout: 200 * time.Millisecond}, nil))

	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprint(conn, "POST /api/compress HTTP/1.1\r\nHost: x\r\nContent-Length: 1000\r\n\r\nhello")
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusRequestTimeout {
		t.Fatalf("status %d, want 408", res.StatusCode)
	}
}

// A new handler is protected without anyone having to ask.
func TestDefaultLimits(t *testing.T) {
	want := Limits{
		MaxBytes:        100 << 20,
		PerMinute:       30,
		Jobs:            2,
		JobWait:         time.Minute,
		JobTimeout:      5 * time.Minute,
		MaxPixels:       64_000_000,
		TransferTimeout: 5 * time.Minute,
	}
	if got := DefaultLimits(); got != want {
		t.Fatalf("DefaultLimits = %+v", got)
	}
}

// Turning the anonymous limit off must not open the door to guessing tokens.
func TestBadTokensAreLimitedWithoutAnonymousLimits(t *testing.T) {
	m, calls := fakeManager(t)
	srv := start(t, newHandler(m, Limits{}, nil))

	perMinute := DefaultLimits().PerMinute
	for i := 0; i < perMinute; i++ {
		if res := post(t, srv, fmt.Sprintf("junk-%d", i), "hi"); res.status != http.StatusUnauthorized {
			t.Fatalf("token %d: %d, want 401", i, res.status)
		}
	}
	if res := post(t, srv, "junk-last", "hi"); res.status != http.StatusTooManyRequests {
		t.Fatalf("over the limit: %d, want 429", res.status)
	}
	if got := calls.Load(); got != int32(perMinute) {
		t.Fatalf("Auth Manager was asked %d times, want %d", got, perMinute)
	}
	// Anonymous callers stay unlimited, as asked.
	if res := post(t, srv, "", "hi"); res.status != http.StatusOK {
		t.Fatalf("anonymous: %d", res.status)
	}
}

func TestOutageDoesNotSpendSignInBudget(t *testing.T) {
	m, change := changingManager(t, adminAnswer)
	change(http.StatusInternalServerError, "")
	srv := start(t, newHandler(m, Limits{PerMinute: 2}, nil))

	for i := 0; i < 5; i++ {
		if res := post(t, srv, "t", "hi"); res.status != http.StatusBadGateway {
			t.Fatalf("during the outage, request %d: %d, want 502", i+1, res.status)
		}
	}
	change(http.StatusOK, adminAnswer)
	if res := post(t, srv, "t", "hi"); res.status != http.StatusOK {
		t.Fatalf("after the outage: %d %s", res.status, res.body)
	}
}
