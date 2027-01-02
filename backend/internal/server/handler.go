// Package server exposes the compression service over HTTP.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/oscarprdev/compress-it/backend/internal/auth"
	"github.com/oscarprdev/compress-it/backend/internal/compress"
	"github.com/oscarprdev/compress-it/backend/internal/storage"
)

// Handler serves the compression API and, optionally, the built frontend.
// Anyone may compress, within the limits. The admin of the app is not limited
// and is the only one who may save to the bucket.
type Handler struct {
	service   *compress.Service
	maxBytes  int64
	staticDir string
	log       *slog.Logger
	auth      auth.Verifier // tells who the admin is
	store     storage.Store // where saved files go, if anywhere
	mux       *http.ServeMux
	csp       string // Content-Security-Policy of every response

	limits   Limits
	requests *rateLimiter // anonymous compressions per client
	signIns  *rateLimiter // failed token checks per client
	// throttledLog keeps cut off clients from flooding the audit log.
	throttledLog *rateLimiter
	queue        slots // anonymous uploads being received or waiting
	jobs         slots // anonymous compressions running
}

// New builds the HTTP handler with the default limits. staticDir may be empty
// to skip serving the frontend. A nil verifier means there is no sign-in.
func New(service *compress.Service, maxBytes int64, staticDir string, log *slog.Logger, verifier auth.Verifier) *Handler {
	if verifier == nil {
		verifier = auth.Open{}
	}
	h := &Handler{service: service, maxBytes: maxBytes, staticDir: staticDir, log: log, auth: verifier, store: storage.None{}, mux: http.NewServeMux(), csp: contentSecurityPolicy(verifier.Config())}
	h.WithLimits(DefaultLimits())
	h.mux.HandleFunc("/api/health", h.health)
	h.mux.HandleFunc("/api/compress", h.compress)
	h.mux.HandleFunc("/api/store", h.save)
	h.mux.HandleFunc("/api/session", h.endSession)
	// Otherwise unknown API paths reach the file server, which drops no-store.
	h.mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	if staticDir != "" {
		h.mux.Handle("/", http.FileServer(http.Dir(staticDir)))
	}
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.securityHeaders(w, r)
	// Bounds how long a request body may trickle in.
	h.readDeadline(w, r, h.limits.TransferTimeout)
	h.mux.ServeHTTP(w, r)
}

// WithLimits replaces the limits on anonymous callers.
func (h *Handler) WithLimits(l Limits) *Handler {
	if l.MaxBytes <= 0 || l.MaxBytes > h.maxBytes {
		l.MaxBytes = h.maxBytes
	}
	h.limits = l
	h.requests = newRateLimiter(l.PerMinute)
	// Bad tokens stay limited even with no limit on anonymous compressions.
	perMinute := l.PerMinute
	if perMinute <= 0 {
		perMinute = DefaultLimits().PerMinute
	}
	h.signIns = newRateLimiter(perMinute)
	h.throttledLog = newRateLimiter(1)
	h.jobs = newSlots(l.Jobs)
	h.queue = newSlots(l.Jobs * queueFactor)
	return h
}

// WithStore lets the admin save files with PUT /api/store. Without it the
// endpoint answers 404.
func (h *Handler) WithStore(s storage.Store) *Handler {
	h.store = s
	return h
}

// readDeadline gives the request body timeout to arrive, or forever when 0.
// Requests without a body are left alone: the server is already reading their
// connection to notice when the client leaves.
func (h *Handler) readDeadline(w http.ResponseWriter, r *http.Request, timeout time.Duration) {
	if r.Body == nil || r.Body == http.NoBody {
		return
	}
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	// Only test recorders don't support deadlines.
	_ = http.NewResponseController(w).SetReadDeadline(deadline)
}

// health is public. auth is null when there is no sign-in, otherwise where the
// page signs the admin in.
func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "auth": h.auth.Config(), "store": h.store.Available(), "anonMaxBytes": h.limits.MaxBytes})
}

// authenticator is auth.Authenticate or auth.AuthenticateFresh.
type authenticator func(auth.Verifier, *http.Request) (*auth.Session, int, string, error)

// identify checks the bearer token, if one was sent. A nil session is an
// anonymous caller. Checking an unknown token costs a call to Auth Manager, so
// a client that keeps sending bad ones is cut off before making more.
func (h *Handler) identify(w http.ResponseWriter, r *http.Request, client string, authenticate authenticator) (*auth.Session, int, string) {
	if auth.BearerToken(r) == "" || h.auth.Config() == nil {
		return nil, 0, ""
	}
	if ok, wait := h.signIns.take(client); !ok {
		retryAfter(w, wait)
		h.throttled(client)
		return nil, http.StatusTooManyRequests, "too many failed sign-ins, wait a minute and try again"
	}
	session, status, msg, cause := authenticate(h.auth, r)
	switch status {
	case http.StatusUnauthorized:
		h.denied(client, "", "rejected_token")
	case http.StatusBadGateway:
		h.audit("auth.unavailable", "error", "err", cause)
	}
	// Only a rejected token counts: an outage is not the caller's fault.
	if status != http.StatusUnauthorized {
		h.signIns.refund(client)
	}
	return session, status, msg
}

// refuse answers an upload that won't be used. The body is read and thrown away
// first: a browser that is still sending often reports a dropped connection
// instead of the answer.
func (h *Handler) refuse(w http.ResponseWriter, r *http.Request, status int, msg string) {
	_, _ = io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, h.limits.MaxBytes))
	writeError(w, status, msg)
}

func (h *Handler) tooLarge(max int64) string {
	return fmt.Sprintf("file is too large, the limit is %d MB", max>>20)
}

func retryAfter(w http.ResponseWriter, wait time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(wait.Seconds())))))
}

func (h *Handler) busy(w http.ResponseWriter, r *http.Request) {
	retryAfter(w, 10*time.Second)
	h.refuse(w, r, http.StatusServiceUnavailable, "the server is busy, try again in a moment")
}

// save keeps a copy of an already compressed file in the bucket.
//
//	PUT /api/store?name=photo.webp
//
// The body is the raw file. Only the admin may call it. It answers
// {"key": ...} with where the file went, 409 when that name is taken and never
// overwrites.
func (h *Handler) save(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		w.Header().Set("Allow", http.MethodPut)
		writeError(w, http.StatusMethodNotAllowed, "use PUT")
		return
	}
	// A save outlives the request, so a cached sign-in is not enough.
	client := clientKey(r, h.limits.ClientIPHeader)
	session, status, msg := h.identify(w, r, client, auth.AuthenticateFresh)
	switch {
	case status != 0:
		h.refuse(w, r, status, msg)
		return
	case session == nil:
		h.denied(client, "", "no_session")
		h.refuse(w, r, http.StatusUnauthorized, "sign in as admin to save files to the bucket")
		return
	case !session.IsAdmin():
		h.denied(client, session.UserID, "not_admin")
		h.refuse(w, r, http.StatusForbidden, "only the admin can save files to the bucket")
		return
	}
	if !h.store.Available() {
		writeError(w, http.StatusNotFound, "saving to the bucket isn't set up")
		return
	}
	if r.ContentLength < 0 {
		writeError(w, http.StatusLengthRequired, "send the file with its length")
		return
	}
	h.readDeadline(w, r, 0)

	name := r.URL.Query().Get("name")
	body := http.MaxBytesReader(w, r.Body, h.maxBytes)
	defer body.Close()
	key, err := h.store.Put(r.Context(), name, r.Header.Get("Content-Type"), r.ContentLength, body)
	if err != nil {
		status, msg, reason := http.StatusBadGateway, "could not save the file to the bucket", "bucket_error"
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			status, msg, reason = http.StatusRequestEntityTooLarge, h.tooLarge(h.maxBytes), "too_large"
		case errors.Is(err, storage.ErrInvalidName):
			status, msg, reason = http.StatusBadRequest, "that file name can't be used", "invalid_name"
		case errors.Is(err, storage.ErrExists):
			status, msg, reason = http.StatusConflict, "a file with that name is already in the bucket", "name_taken"
		default:
			h.log.Error("save to bucket", "err", err)
		}
		h.audit("bucket.save", "failed", "userId", session.UserID, "reason", reason)
		writeError(w, status, msg)
		return
	}
	h.audit("bucket.save", "ok", "userId", session.UserID)
	writeJSON(w, http.StatusOK, map[string]string{"key": key})
}

// compress takes the raw file as the request body.
//
//	POST /api/compress?name=photo.png&format=jpeg
//
// It answers with the compressed bytes and these headers:
//
//	X-Format    chosen format id
//	X-Formats   comma separated ids the file can be converted to
//	X-Filename  URL-encoded download name
//
// Signing in is optional. The admin skips the limits, everyone else gets 413,
// 429 or 503 when they cross one. Both temp files are removed before the
// request ends.
func (h *Handler) compress(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	client := clientKey(r, h.limits.ClientIPHeader)
	session, status, msg := h.identify(w, r, client, auth.Authenticate)
	if status != 0 {
		h.refuse(w, r, status, msg)
		return
	}

	admin := session.IsAdmin()
	maxBytes, maxPixels := h.maxBytes, int64(0)
	dequeue := func() {}
	if !admin {
		maxBytes, maxPixels = h.limits.MaxBytes, h.limits.MaxPixels
		if ok, wait := h.requests.take(client); !ok {
			retryAfter(w, wait)
			h.refuse(w, r, http.StatusTooManyRequests, "too many files at once, wait a minute and try again")
			return
		}
		if r.ContentLength > maxBytes {
			h.refuse(w, r, http.StatusRequestEntityTooLarge, h.tooLarge(maxBytes))
			return
		}
		var ok bool
		if dequeue, ok = h.queue.acquire(r.Context(), h.limits.JobWait); !ok {
			h.busy(w, r)
			return
		}
		defer dequeue()
		// Restart the clock: waiting for a place isn't the client's fault.
		h.readDeadline(w, r, h.limits.TransferTimeout)
	} else {
		h.readDeadline(w, r, 0)
	}

	name := filepath.Base(strings.TrimSpace(r.URL.Query().Get("name")))
	if name == "" || name == "." || name == "/" {
		name = "file"
	}
	formatID := strings.ToLower(r.URL.Query().Get("format"))

	src, err := h.saveUpload(w, r, name, maxBytes)
	if err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, h.tooLarge(maxBytes))
		case errors.Is(err, os.ErrDeadlineExceeded):
			writeError(w, http.StatusRequestTimeout, "the upload took too long")
		default:
			h.log.Error("save upload", "err", err)
			writeError(w, http.StatusBadRequest, "could not read the file")
		}
		return
	}
	defer os.Remove(src.Path)
	src.MaxPixels = maxPixels

	ctx := r.Context()
	release := func() {}
	if !admin {
		var ok bool
		if release, ok = h.jobs.acquire(ctx, h.limits.JobWait); !ok {
			h.busy(w, r)
			return
		}
		defer release()
		if h.limits.JobTimeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, h.limits.JobTimeout)
			defer cancel()
		}
	}

	res, err := h.service.Compress(ctx, src, formatID)
	if err != nil {
		switch {
		case errors.Is(err, compress.ErrUnsupportedFormat):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, compress.ErrTooManyPixels):
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("image is too large, the limit is %d megapixels", maxPixels/1_000_000))
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			h.log.Warn("compression timed out", "format", formatID)
			writeError(w, http.StatusUnprocessableEntity, "compressing this file took too long")
		default:
			h.log.Error("compress", "format", formatID, "err", err)
			writeError(w, http.StatusUnprocessableEntity, "could not compress this file: "+err.Error())
		}
		return
	}
	defer res.Cleanup()
	// The upload is done with, and so are the slots: sending can be slow.
	_ = os.Remove(src.Path)
	release()
	dequeue()

	out, err := os.Open(res.Path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the result")
		return
	}
	defer out.Close()

	ids := make([]string, 0, len(res.Formats))
	for _, f := range res.Formats {
		ids = append(ids, f.ID)
	}

	if !admin && h.limits.TransferTimeout > 0 {
		// A client that stops reading must not keep the result on disk.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(h.limits.TransferTimeout))
	}
	hdr := w.Header()
	hdr.Set("Content-Type", res.Format.MIME)
	hdr.Set("Content-Length", strconv.FormatInt(res.Size, 10))
	hdr.Set("X-Format", res.Format.ID)
	hdr.Set("X-Formats", strings.Join(ids, ","))
	hdr.Set("X-Filename", url.PathEscape(res.Name))
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, out); err != nil {
		h.log.Warn("send result", "err", err)
	}
}

// saveUpload streams the body to a temp file and detects its content type.
func (h *Handler) saveUpload(w http.ResponseWriter, r *http.Request, name string, maxBytes int64) (compress.Source, error) {
	body := http.MaxBytesReader(w, r.Body, maxBytes)
	defer body.Close()

	tmp, err := os.CreateTemp("", "compress-in-*")
	if err != nil {
		return compress.Source{}, err
	}
	size, err := io.Copy(tmp, body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp.Name())
		return compress.Source{}, err
	}

	src := compress.Source{Name: name, Size: size, Path: tmp.Name()}
	src.MIME = detectMIME(r.Header.Get("Content-Type"), name, tmp.Name())
	return src, nil
}

// detectMIME trusts a specific Content-Type, then the extension, then sniffs
// the first bytes.
func detectMIME(header, name, path string) string {
	if t, _, err := mime.ParseMediaType(header); err == nil && t != "application/octet-stream" {
		return t
	}
	if t, _, err := mime.ParseMediaType(mime.TypeByExtension(filepath.Ext(name))); err == nil {
		return t
	}
	f, err := os.Open(path)
	if err != nil {
		return "application/octet-stream"
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, _ := io.ReadFull(f, buf)
	t, _, _ := mime.ParseMediaType(http.DetectContentType(buf[:n]))
	return t
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
