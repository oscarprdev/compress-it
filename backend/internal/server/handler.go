// Package server exposes the compression service over HTTP.
package server

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/oscarprdev/compress-it/backend/internal/auth"
	"github.com/oscarprdev/compress-it/backend/internal/compress"
)

// Handler serves the compression API and, optionally, the built frontend.
type Handler struct {
	service   *compress.Service
	maxBytes  int64
	staticDir string
	log       *slog.Logger
	auth      auth.Verifier // who may compress
	demo      auth.Demo     // the shared demo account, if any
	mux       *http.ServeMux
}

// New builds the HTTP handler. staticDir may be empty to skip serving the
// frontend. A nil verifier lets everyone compress.
func New(service *compress.Service, maxBytes int64, staticDir string, log *slog.Logger, verifier auth.Verifier) *Handler {
	if verifier == nil {
		verifier = auth.Open{}
	}
	h := &Handler{service: service, maxBytes: maxBytes, staticDir: staticDir, log: log, auth: verifier, demo: auth.NoDemo{}, mux: http.NewServeMux()}
	h.mux.HandleFunc("/api/health", h.health)
	h.mux.HandleFunc("/api/demo-login", h.demoLogin)
	h.mux.HandleFunc("/api/compress", h.compress)
	if staticDir != "" {
		h.mux.Handle("/", http.FileServer(http.Dir(staticDir)))
	}
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

// WithDemo offers a shared demo account: POST /api/demo-login signs in with it.
func (h *Handler) WithDemo(d auth.Demo) *Handler {
	h.demo = d
	return h
}

// demoLogin hands the page a token for the demo user, so its password stays here.
func (h *Handler) demoLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	if !h.demo.Available() {
		writeError(w, http.StatusNotFound, "no demo account")
		return
	}
	token, err := h.demo.SignIn(r.Context(), r.Header.Get("Origin"))
	if err != nil {
		h.log.Error("demo sign-in", "err", err)
		writeError(w, http.StatusBadGateway, "could not open the demo, try again in a moment")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

// health is public. auth is null when no sign-in is needed, otherwise where
// the page signs users in.
func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "auth": h.auth.Config(), "demo": h.demo.Available()})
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
func (h *Handler) compress(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	if _, status, msg := auth.Authenticate(h.auth, r); status != 0 {
		writeError(w, status, msg)
		return
	}

	name := filepath.Base(strings.TrimSpace(r.URL.Query().Get("name")))
	if name == "" || name == "." || name == "/" {
		name = "file"
	}
	formatID := strings.ToLower(r.URL.Query().Get("format"))

	src, err := h.saveUpload(w, r, name)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "file is too large")
			return
		}
		h.log.Error("save upload", "err", err)
		writeError(w, http.StatusBadRequest, "could not read the file")
		return
	}
	defer os.Remove(src.Path)

	res, err := h.service.Compress(r.Context(), src, formatID)
	if err != nil {
		if errors.Is(err, compress.ErrUnsupportedFormat) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		h.log.Error("compress", "name", name, "format", formatID, "err", err)
		writeError(w, http.StatusUnprocessableEntity, "could not compress this file: "+err.Error())
		return
	}
	defer res.Cleanup()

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
func (h *Handler) saveUpload(w http.ResponseWriter, r *http.Request, name string) (compress.Source, error) {
	body := http.MaxBytesReader(w, r.Body, h.maxBytes)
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
