package main

import (
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"time"

	"github.com/oscarprdev/compress-it/backend/internal/compress"
	"github.com/oscarprdev/compress-it/backend/internal/server"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on")
	static := flag.String("static", "../frontend/dist", "built frontend to serve (empty to disable)")
	maxMB := flag.Int64("max-mb", 1024, "max upload size in MB")
	quality := flag.Int("quality", 75, "image quality from 1 to 100 (JPEG, WebP and AVIF)")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	// Most specific strategies first, the archive fallback last.
	compressors := []compress.Compressor{compress.NewImageCompressor(*quality)}
	if ffmpeg, err := exec.LookPath("ffmpeg"); err == nil {
		compressors = append(compressors, compress.NewMediaCompressor(ffmpeg))
		log.Info("video and audio enabled", "ffmpeg", ffmpeg)
	} else {
		log.Warn("ffmpeg not found, video and audio will only be archived")
	}
	compressors = append(compressors, compress.NewArchiveCompressor(9))

	staticDir := *static
	if staticDir != "" {
		if info, err := os.Stat(staticDir); err != nil || !info.IsDir() {
			log.Info("frontend build not found, serving the API only", "static", staticDir)
			staticDir = ""
		}
	}

	handler := server.New(compress.NewService(compressors...), *maxMB<<20, staticDir, log)
	srv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Info("listening", "url", "http://"+*addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}
