package compress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
)

// ErrUnsupportedFormat is returned when the requested format can't be
// produced for the given file.
var ErrUnsupportedFormat = errors.New("unsupported output format")

// Result is a compressed file written to a temporary path. The caller owns
// the file and must remove it with Cleanup.
type Result struct {
	Path    string
	Name    string
	Size    int64
	Format  Format
	Formats []Format
}

// Cleanup removes the temporary output file.
func (r *Result) Cleanup() {
	_ = os.Remove(r.Path)
}

// Service picks a compressor strategy for each file and runs it.
type Service struct {
	compressors []Compressor
}

// NewService builds a service. Compressors are tried in order, so put the
// most specific ones (images, media) before generic fallbacks (archives).
func NewService(compressors ...Compressor) *Service {
	return &Service{compressors: compressors}
}

type option struct {
	compressor Compressor
	format     Format
}

// options lists every format available for src, without duplicates.
func (s *Service) options(src Source) []option {
	var opts []option
	seen := map[string]bool{}
	for _, c := range s.compressors {
		if !c.Supports(src) {
			continue
		}
		for _, f := range c.Formats(src) {
			if seen[f.ID] {
				continue
			}
			seen[f.ID] = true
			opts = append(opts, option{compressor: c, format: f})
		}
	}
	return opts
}

// resolve finds the option for formatID. An empty formatID picks the default:
// the source's own format when available, otherwise the first one.
func resolve(opts []option, src Source, formatID string) (option, error) {
	if len(opts) == 0 {
		return option{}, ErrUnsupportedFormat
	}
	if formatID == "" {
		for _, o := range opts {
			if o.format.matchesSource(src.Ext()) {
				return o, nil
			}
		}
		return opts[0], nil
	}
	for _, o := range opts {
		if o.format.ID == formatID {
			return o, nil
		}
	}
	return option{}, fmt.Errorf("%w: %q", ErrUnsupportedFormat, formatID)
}

// Compress encodes src into formatID (or the default format when empty).
// If the output is not smaller than the input and the format didn't change,
// the original bytes are returned instead, so a file never gets heavier.
func (s *Service) Compress(ctx context.Context, src Source, formatID string) (*Result, error) {
	opts := s.options(src)
	chosen, err := resolve(opts, src, formatID)
	if err != nil {
		return nil, err
	}

	out, err := os.CreateTemp("", "compress-out-*")
	if err != nil {
		return nil, err
	}
	res := &Result{
		Path:   out.Name(),
		Name:   chosen.format.OutputName(src.Name),
		Format: chosen.format,
	}
	for _, o := range opts {
		res.Formats = append(res.Formats, o.format)
	}

	err = chosen.compressor.Compress(ctx, src, chosen.format, out)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		res.Cleanup()
		return nil, err
	}

	info, err := os.Stat(res.Path)
	if err != nil {
		res.Cleanup()
		return nil, err
	}
	res.Size = info.Size()

	if res.Size >= src.Size && chosen.format.matchesSource(src.Ext()) {
		if err := copyFile(src.Path, res.Path); err != nil {
			res.Cleanup()
			return nil, err
		}
		res.Size = src.Size
		res.Name = src.Name
	}
	return res, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
