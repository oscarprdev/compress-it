// Package compress holds the compression strategies and the service that
// picks the right one for each uploaded file.
package compress

import (
	"context"
	"io"
	"path/filepath"
	"strings"
)

// Format is an output type a compressor can produce.
type Format struct {
	// ID is the stable identifier the client sends back (e.g. "jpeg").
	ID string
	// Ext is the file extension of the output, including the dot.
	Ext string
	// MIME is the content type of the output.
	MIME string
	// SourceExts are input extensions that already are this format. Used to
	// keep a file in its own format by default.
	SourceExts []string
	// Wraps is true when the output contains the original file (archives),
	// so the download name keeps the original extension: "a.png" -> "a.png.gz".
	Wraps bool
}

// Source describes an uploaded file stored in a temporary path.
type Source struct {
	Name string
	MIME string
	Size int64
	Path string
	// MaxPixels caps the pixels an image or video may decode to, 0 for no cap.
	MaxPixels int64
}

// Ext returns the lower-cased extension of the source file name.
func (s Source) Ext() string {
	return strings.ToLower(filepath.Ext(s.Name))
}

// Compressor is the strategy every kind of file implements.
type Compressor interface {
	// Supports reports whether this compressor can handle the source.
	Supports(src Source) bool
	// Formats lists the output formats available for the source, best first.
	Formats(src Source) []Format
	// Compress writes the source, encoded as format, into dst.
	Compress(ctx context.Context, src Source, format Format, dst io.Writer) error
}

func (f Format) matchesSource(ext string) bool {
	for _, e := range f.SourceExts {
		if e == ext {
			return true
		}
	}
	return false
}

// OutputName builds the download file name for a source encoded as format.
func (f Format) OutputName(sourceName string) string {
	if f.Wraps {
		return sourceName + f.Ext
	}
	base := strings.TrimSuffix(sourceName, filepath.Ext(sourceName))
	return base + f.Ext
}
