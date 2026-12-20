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
		WithDemo(newDemo(log, verifier)).
		WithStore(newStore(log, verifier))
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

// newStore lets users with the bucket:store permission save files to a
// my-r2-bucket service when BUCKET_URL and BUCKET_API_KEY are set. Files go
// under BUCKET_FOLDER (default compress-it), where the other apps can see them.
func newStore(log *slog.Logger, v auth.Verifier) storage.Store {
	url, key := os.Getenv("BUCKET_URL"), os.Getenv("BUCKET_API_KEY")
	if url == "" || key == "" {
		return storage.None{}
	}
	if _, signIn := v.(*auth.Manager); !signIn {
		// Nobody has a permission without a sign-in, so nobody could save.
		log.Warn("BUCKET_URL is set but AUTH_URL is not, saving to the bucket stays off")
		return storage.None{}
	}
	folder := envString("BUCKET_FOLDER", "compress-it")
	log.Info("saving to the bucket is on", "url", url, "folder", folder)
	return storage.NewBucket(storage.BucketConfig{URL: url, APIKey: key, Folder: folder}, nil)
}

// newDemo enables the shared demo account when DEMO_EMAIL and DEMO_PASSWORD
// are set and sign-in goes through Auth Manager.
func newDemo(log *slog.Logger, v auth.Verifier) auth.Demo {
	manager, ok := v.(*auth.Manager)
	email, password := os.Getenv("DEMO_EMAIL"), os.Getenv("DEMO_PASSWORD")
	if !ok || email == "" || password == "" {
		return auth.NoDemo{}
	}
	log.Info("demo account enabled", "email", email)
	return auth.NewDemoAccount(manager, email, password)
}

// newAuth picks the sign-in strategy: Auth Manager when AUTH_URL is set,
// otherwise anyone can compress (fine on a laptop).
func newAuth(log *slog.Logger) auth.Verifier {
	url := os.Getenv("AUTH_URL")
	if url == "" {
		log.Warn("AUTH_URL is not set, anyone can use the API")
		return auth.Open{}
	}
	appID := envString("AUTH_APP_ID", "compress-it")
	log.Info("sign-in through Auth Manager", "url", url, "app", appID)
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
