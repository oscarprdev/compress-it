package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeBucket stands in for the my-r2-bucket service: it keeps what it gets and
// answers 409 for a name it already has.
type fakeBucket struct {
	files map[string]string
	types map[string]string
}

func (f *fakeBucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer secret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPut || r.URL.Query().Get("overwrite") != "false" || !strings.HasPrefix(r.URL.Path, "/v1/objects/") {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, "/v1/objects/")
	if _, taken := f.files[key]; taken {
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"error":{"code":"exists","message":"already there"}}`))
		return
	}
	data, _ := io.ReadAll(r.Body)
	f.files[key] = string(data)
	f.types[key] = r.Header.Get("Content-Type")
	w.WriteHeader(http.StatusCreated)
}

func TestBucketPut(t *testing.T) {
	fake := &fakeBucket{files: map[string]string{}, types: map[string]string{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	var store Store = NewBucket(BucketConfig{URL: srv.URL + "/", APIKey: "secret", Folder: "/compress-it/"}, srv.Client())

	if !store.Available() {
		t.Fatal("a bucket must be available")
	}

	key, err := store.Put(context.Background(), "my photo.webp", "image/webp", 5, strings.NewReader("bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if key != "compress-it/my photo.webp" {
		t.Fatalf("key = %q", key)
	}
	if fake.files["compress-it/my photo.webp"] != "bytes" {
		t.Fatalf("stored files = %v", fake.files)
	}
	if fake.types["compress-it/my photo.webp"] != "image/webp" {
		t.Fatalf("content type = %q", fake.types["compress-it/my photo.webp"])
	}

	// Saving the same name again never overwrites.
	if _, err := store.Put(context.Background(), "my photo.webp", "image/webp", 5, strings.NewReader("newer")); !errors.Is(err, ErrExists) {
		t.Fatalf("second put = %v, want ErrExists", err)
	}
	if fake.files["compress-it/my photo.webp"] != "bytes" {
		t.Fatal("the stored file was overwritten")
	}
}

func TestBucketRejectsBadNamesAndKeys(t *testing.T) {
	fake := &fakeBucket{files: map[string]string{}, types: map[string]string{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	for _, name := range []string{"", ".", "..", "  "} {
		store := NewBucket(BucketConfig{URL: srv.URL, APIKey: "secret"}, srv.Client())
		if _, err := store.Put(context.Background(), name, "", 1, strings.NewReader("x")); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Put(%q) = %v, want ErrInvalidName", name, err)
		}
	}

	// A path in the name is cut down to the file name, so it can't leave the folder.
	store := NewBucket(BucketConfig{URL: srv.URL, APIKey: "secret", Folder: "compress-it"}, srv.Client())
	key, err := store.Put(context.Background(), "../../secrets/a.txt", "text/plain", 1, strings.NewReader("x"))
	if err != nil || key != "compress-it/a.txt" {
		t.Fatalf("Put with a path = %q, %v", key, err)
	}

	// A wrong API key is an error, not ErrExists.
	bad := NewBucket(BucketConfig{URL: srv.URL, APIKey: "nope"}, srv.Client())
	if _, err := bad.Put(context.Background(), "b.txt", "", 1, strings.NewReader("x")); err == nil || errors.Is(err, ErrExists) {
		t.Fatalf("bad key = %v, want a plain error", err)
	}
}

func TestNone(t *testing.T) {
	var store Store = None{}
	if store.Available() {
		t.Fatal("None must not be available")
	}
	if _, err := store.Put(context.Background(), "a.txt", "", 1, strings.NewReader("x")); !errors.Is(err, ErrDisabled) {
		t.Fatalf("Put = %v, want ErrDisabled", err)
	}
}

// Errors end up in logs, which never hold file names.
func TestErrorsDoNotNameTheFile(t *testing.T) {
	for _, url := range []string{"127.0.0.1:1", "http://127.0.0.1:1"} {
		b := NewBucket(BucketConfig{URL: url, APIKey: "k", Folder: "f"}, nil)
		_, err := b.Put(context.Background(), "private.png", "image/png", 2, strings.NewReader("hi"))
		if err == nil || strings.Contains(err.Error(), "private.png") {
			t.Fatalf("%s: err = %v", url, err)
		}
	}
}
