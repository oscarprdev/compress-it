package server

import (
	"context"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// Limits protect the server from callers who aren't the admin. A zero value
// turns that limit off.
type Limits struct {
	MaxBytes   int64         // largest upload, never above the server's own maximum
	PerMinute  int           // requests per client, and separately bad tokens per client
	Jobs       int           // compressions running at once
	JobWait    time.Duration // how long a request waits for one of them
	JobTimeout time.Duration // how long a compression may run
	MaxPixels  int64         // largest image or video frame to decode
	// TransferTimeout is how long a client has to send its file, and again to
	// receive the result.
	TransferTimeout time.Duration
	// ClientIPHeader is the header a trusted proxy puts the client's address
	// in. Empty uses the connection's address, since anyone can send a header.
	ClientIPHeader string
}

// DefaultLimits are what a public server starts with.
func DefaultLimits() Limits {
	return Limits{
		MaxBytes:        100 << 20,
		PerMinute:       30,
		Jobs:            2,
		JobWait:         time.Minute,
		JobTimeout:      5 * time.Minute,
		MaxPixels:       64_000_000,
		TransferTimeout: 5 * time.Minute,
	}
}

// queueFactor bounds how many anonymous uploads sit on disk per running job.
const queueFactor = 4

// slots lets a fixed number of callers through at once. A nil one lets everyone.
type slots chan struct{}

func newSlots(n int) slots {
	if n <= 0 {
		return nil
	}
	return make(slots, n)
}

// acquire waits up to wait for a slot. The returned function gives it back and
// is safe to call twice.
func (s slots) acquire(ctx context.Context, wait time.Duration) (release func(), ok bool) {
	if s == nil {
		return func() {}, true
	}
	release = sync.OnceFunc(func() { <-s })
	select {
	case s <- struct{}{}:
		return release, true
	default:
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case s <- struct{}{}:
		return release, true
	case <-timer.C:
	case <-ctx.Done():
	}
	return nil, false
}

// maxClients bounds the memory the rate limiter can be made to use.
const maxClients = 10_000

// rateLimiter is a token bucket per client, kept in memory.
type rateLimiter struct {
	perMinute int
	now       func() time.Time

	mu      sync.Mutex
	buckets map[string]bucket
}

type bucket struct {
	tokens float64
	at     time.Time
}

func newRateLimiter(perMinute int) *rateLimiter {
	return &rateLimiter{perMinute: perMinute, now: time.Now, buckets: map[string]bucket{}}
}

// refilled is what the client has now.
func (l *rateLimiter) refilled(key string, now time.Time) float64 {
	b, ok := l.buckets[key]
	if !ok {
		return float64(l.perMinute)
	}
	return math.Min(float64(l.perMinute), b.tokens+now.Sub(b.at).Minutes()*float64(l.perMinute))
}

// take uses one request of the client. When none is left it says how long
// until the next one.
func (l *rateLimiter) take(key string) (ok bool, retryAfter time.Duration) {
	if l.perMinute <= 0 {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	tokens := l.refilled(key, now)
	if tokens < 1 {
		return false, time.Duration((1 - tokens) / float64(l.perMinute) * float64(time.Minute))
	}
	if len(l.buckets) >= maxClients {
		l.sweep(now)
	}
	l.buckets[key] = bucket{tokens - 1, now}
	return true, 0
}

// refund gives back a request that turned out not to count.
func (l *rateLimiter) refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, ok := l.buckets[key]; ok {
		b.tokens++
		l.buckets[key] = b
	}
}

// sweep forgets clients whose bucket is full again, or everyone when that
// isn't enough.
func (l *rateLimiter) sweep(now time.Time) {
	for key := range l.buckets {
		if l.refilled(key, now) >= float64(l.perMinute) {
			delete(l.buckets, key)
		}
	}
	if len(l.buckets) >= maxClients {
		clear(l.buckets)
	}
}

// clientKey is what rate limits are counted by: the client's IPv4 address, or
// its IPv6 /64, since one machine usually owns the whole block. header names
// the trusted proxy header, if there is one.
func clientKey(r *http.Request, header string) string {
	if header != "" {
		if values := r.Header.Values(header); len(values) > 0 {
			// Proxies append, so only the last entry comes from ours.
			list := strings.Split(values[len(values)-1], ",")
			if ip, err := netip.ParseAddr(strings.TrimSpace(list[len(list)-1])); err == nil {
				return ipKey(ip)
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ipKey(ip)
	}
	return host
}

func ipKey(ip netip.Addr) string {
	ip = ip.Unmap()
	if ip.Is6() {
		if block, err := ip.Prefix(64); err == nil {
			return block.String()
		}
	}
	return ip.String()
}
