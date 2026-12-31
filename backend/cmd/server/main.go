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

	"github.com/oscarprdev/compress-it/backend/internal/auth"
	"github.com/oscarprdev/compress-it/backend/internal/compress"
	"github.com/oscarprdev/compress-it/backend/internal/server"
	"github.com/oscarprdev/compress-it/backend/internal/storage"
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

	verifier := newAuth(log)
	handler := server.New(compress.NewService(compressors...), *maxMB<<20, staticDir, log, verifier).
		WithLimits(newLimits(log)).
		WithStore(newStore(log, verifier))
	srv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	log.Info("listening", "url", "http://"+*addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

// newLimits reads the limits on anonymous callers. 0 turns one off.
func newLimits(log *slog.Logger) server.Limits {
	d := server.DefaultLimits()
	l := server.Limits{
		MaxBytes:        int64(envInt("ANON_MAX_MB", int(d.MaxBytes>>20))) << 20,
		PerMinute:       envInt("ANON_RATE_PER_MINUTE", d.PerMinute),
		Jobs:            envInt("ANON_MAX_JOBS", d.Jobs),
		JobWait:         envDuration(log, "ANON_JOB_WAIT", d.JobWait),
		JobTimeout:      envDuration(log, "ANON_JOB_TIMEOUT", d.JobTimeout),
		MaxPixels:       int64(envInt("ANON_MAX_MEGAPIXELS", int(d.MaxPixels/1_000_000))) * 1_000_000,
		TransferTimeout: envDuration(log, "ANON_TRANSFER_TIMEOUT", d.TransferTimeout),
		ClientIPHeader:  os.Getenv("CLIENT_IP_HEADER"),
	}
	log.Info("limits for anonymous users", "maxMB", l.MaxBytes>>20, "perMinute", l.PerMinute, "jobs", l.Jobs,
		"jobTimeout", l.JobTimeout, "maxMegapixels", l.MaxPixels/1_000_000, "clientIPHeader", l.ClientIPHeader)
	return l
}

// newStore lets the admin save files to a my-r2-bucket service when BUCKET_URL
// and BUCKET_API_KEY are set. Files go under BUCKET_FOLDER (default
// compress-it), where the other apps can see them.
func newStore(log *slog.Logger, v auth.Verifier) storage.Store {
	url, key := os.Getenv("BUCKET_URL"), os.Getenv("BUCKET_API_KEY")
	if url == "" || key == "" {
		return storage.None{}
	}
	if v.Config() == nil {
		// Nobody is admin without a sign-in, so nobody could save.
		log.Warn("BUCKET_URL is set but AUTH_URL is not, saving to the bucket stays off")
		return storage.None{}
	}
	folder := envString("BUCKET_FOLDER", "compress-it")
	log.Info("saving to the bucket is on", "url", url, "folder", folder)
	return storage.NewBucket(storage.BucketConfig{URL: url, APIKey: key, Folder: folder}, nil)
}

// newAuth picks the sign-in strategy: Auth Manager when AUTH_URL is set,
// otherwise there is no sign-in and every caller is anonymous.
func newAuth(log *slog.Logger) auth.Verifier {
	url := os.Getenv("AUTH_URL")
	if url == "" {
		log.Warn("AUTH_URL is not set, there is no admin sign-in")
		return auth.Open{}
	}
	appID := envString("AUTH_APP_ID", "compress-it")
	log.Info("admin sign-in through Auth Manager", "url", url, "app", appID)
	return auth.NewManager(url, appID, nil)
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

// envDuration reads values like "90s" or "5m".
func envDuration(log *slog.Logger, key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		log.Warn("not a duration, using the default", "variable", key, "value", v, "default", fallback)
		return fallback
	}
	return d
}
