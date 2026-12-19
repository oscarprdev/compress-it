package main

import (
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/oscarprdev/compress-it/backend/internal/compress"
	"github.com/oscarprdev/compress-it/backend/internal/server"
)

func main() {
	// Hosts like Railway set PORT and expect the app on every interface.
	defaultAddr := "127.0.0.1:8080"
	if port := os.Getenv("PORT"); port != "" {
		defaultAddr = "0.0.0.0:" + port
	}

	// Flags win over environment variables, which win over the defaults.
	addr := flag.String("addr", defaultAddr, "address to listen on (env PORT)")
	static := flag.String("static", envString("STATIC_DIR", "../frontend/dist"), "built frontend to serve, empty to disable (env STATIC_DIR)")
	maxMB := flag.Int64("max-mb", int64(envInt("MAX_MB", 1024)), "max upload size in MB (env MAX_MB)")
	quality := flag.Int("quality", envInt("QUALITY", 75), "image quality from 1 to 100 for JPEG, WebP and AVIF (env QUALITY)")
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

func envString(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return n
	}
	return fallback
}
