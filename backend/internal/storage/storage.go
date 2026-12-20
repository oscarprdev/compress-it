// Package storage keeps a copy of a compressed file outside the browser, in a
// bucket other apps can read. Compression itself stays stateless: files only
// get here when a user with permission asks for it.
package storage

import (
	"context"
	"errors"
	"io"
)

var (
	// ErrExists means a file with that name is already stored.
	ErrExists = errors.New("storage: a file with that name already exists")
	// ErrDisabled means this deployment has no bucket.
	ErrDisabled = errors.New("storage: no bucket configured")
	// ErrInvalidName means the name can't be used as a file name.
	ErrInvalidName = errors.New("storage: invalid file name")
)

// Store is the strategy for where saved files go. Bucket writes to a
// my-r2-bucket service, None is for deployments without one.
type Store interface {
	// Available reports whether Put can work.
	Available() bool
	// Put saves size bytes read from body as name, and returns the key the
	// file got. It never overwrites: it fails with ErrExists instead.
	Put(ctx context.Context, name, contentType string, size int64, body io.Reader) (key string, err error)
}

// None is the Store of a deployment without a bucket.
type None struct{}

// Available reports that there is no bucket.
func (None) Available() bool { return false }

// Put always fails.
func (None) Put(context.Context, string, string, int64, io.Reader) (string, error) {
	return "", ErrDisabled
}
