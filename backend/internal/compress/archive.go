package compress

import (
	"archive/zip"
	"compress/flate"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"time"
)

var (
	formatGzip = Format{ID: "gzip", Ext: ".gz", MIME: "application/gzip", Wraps: true}
	formatZip  = Format{ID: "zip", Ext: ".zip", MIME: "application/zip", Wraps: true}
)

// ArchiveCompressor packs any file into a GZIP or ZIP archive. It supports
// every file, so it works as the fallback strategy.
type ArchiveCompressor struct {
	level int
}

// NewArchiveCompressor builds an archive strategy. level follows
// compress/flate (1 = fastest, 9 = smallest).
func NewArchiveCompressor(level int) *ArchiveCompressor {
	return &ArchiveCompressor{level: level}
}

func (c *ArchiveCompressor) Supports(Source) bool { return true }

func (c *ArchiveCompressor) Formats(Source) []Format {
	return []Format{formatGzip, formatZip}
}

func (c *ArchiveCompressor) Compress(ctx context.Context, src Source, format Format, dst io.Writer) error {
	in, err := os.Open(src.Path)
	if err != nil {
		return err
	}
	defer in.Close()

	switch format.ID {
	case formatGzip.ID:
		return c.gzip(src, in, dst)
	case formatZip.ID:
		return c.zip(src, in, dst)
	}
	return fmt.Errorf("%w: %q", ErrUnsupportedFormat, format.ID)
}

func (c *ArchiveCompressor) gzip(src Source, in io.Reader, dst io.Writer) error {
	zw, err := gzip.NewWriterLevel(dst, c.level)
	if err != nil {
		return err
	}
	zw.Name = src.Name
	zw.ModTime = time.Now()
	if _, err := io.Copy(zw, in); err != nil {
		zw.Close()
		return err
	}
	return zw.Close()
}

func (c *ArchiveCompressor) zip(src Source, in io.Reader, dst io.Writer) error {
	zw := zip.NewWriter(dst)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, c.level)
	})
	w, err := zw.CreateHeader(&zip.FileHeader{
		Name:     src.Name,
		Method:   zip.Deflate,
		Modified: time.Now(),
	})
	if err != nil {
		zw.Close()
		return err
	}
	if _, err := io.Copy(w, in); err != nil {
		zw.Close()
		return err
	}
	return zw.Close()
}
