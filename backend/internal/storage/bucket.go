package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// BucketConfig points at a my-r2-bucket service
// (github.com/oscarprdev/my-r2-bucket), an HTTP API in front of an R2 bucket.
type BucketConfig struct {
	URL    string // e.g. https://my-r2-bucket-production.up.railway.app
	APIKey string // one of the service's API_KEYS
	Folder string // every file goes under this folder, so the bucket can be shared
}

// Bucket saves files through a my-r2-bucket service, so this app needs an API
// key instead of R2 credentials.
type Bucket struct {
	base   string
	key    string
	folder string // "" or ending in "/"
	client *http.Client
}

// NewBucket builds a Bucket. The HTTP client is injected so tests can stub it;
// nil gets one with a generous timeout, since files can be large.
func NewBucket(cfg BucketConfig, client *http.Client) *Bucket {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	folder := strings.Trim(cfg.Folder, "/")
	if folder != "" {
		folder += "/"
	}
	return &Bucket{base: strings.TrimRight(cfg.URL, "/"), key: cfg.APIKey, folder: folder, client: client}
}

// Available reports that a bucket is configured.
func (*Bucket) Available() bool { return true }

// Put uploads the file to <folder>/<name>. The service answers 409 when the
// name is taken, which becomes ErrExists.
func (b *Bucket) Put(ctx context.Context, name, contentType string, size int64, body io.Reader) (string, error) {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == ".." || name == "/" || strings.ContainsAny(name, "\x00\\") {
		return "", ErrInvalidName
	}
	key := b.folder + name

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, b.base+"/v1/objects/"+escapeKey(key)+"?overwrite=false", body)
	if err != nil {
		return "", fmt.Errorf("bucket: %w", withoutURL(err))
	}
	// The service streams to R2, so it needs the length up front.
	req.ContentLength = size
	req.Header.Set("Authorization", "Bearer "+b.key)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	res, err := b.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("bucket: %w", withoutURL(err))
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))

	switch {
	case res.StatusCode == http.StatusConflict:
		return "", ErrExists
	case res.StatusCode >= 300:
		// The service's message may name the file, its code doesn't.
		var e struct {
			Error struct{ Code string } `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		return "", fmt.Errorf("bucket: PUT: %s %s", res.Status, e.Error.Code)
	}
	return key, nil
}

// escapeKey escapes each segment of the key and keeps the slashes, which the
// service reads as folders.
func escapeKey(key string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// withoutURL keeps only the cause of a url.Error, which repeats the URL and so
// the file name. Errors from Put end up in logs.
func withoutURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}
