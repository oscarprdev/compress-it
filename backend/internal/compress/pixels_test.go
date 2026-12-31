package compress

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/gif"
	"io"
	"testing"
)

// gifWith puts blocks between the screen descriptor (and global color table)
// of a GIF and whatever followed it.
func gifWith(data, blocks []byte) []byte {
	at := 13
	if data[10]&0x80 != 0 {
		at += 3 << (data[10]&7 + 1)
	}
	return bytes.Join([][]byte{data[:at], blocks, data[at:]}, nil)
}

// image/gif reads extensions in ways the size byte doesn't say. A walker that
// disagrees stops early and counts no frames, while the decoder reads them all.
func TestGIFExtensionsAreReadLikeTheDecoder(t *testing.T) {
	cases := map[string][]byte{
		// A plain text extension is always 13 bytes, whatever its size byte.
		"plain text with a zero size byte": append(append([]byte{0x21, 0x01}, make([]byte, 13)...), 0),
		// An application extension of size 0 still has data sub-blocks.
		"application with size zero": {0x21, 0xFF, 0x00, 0x03, 'a', 'b', 'c', 0x00},
	}
	for name, extension := range cases {
		t.Run(name, func(t *testing.T) {
			data := gifWith(animatedGIF(t, 10, 10, 10), extension)
			anim, err := gif.DecodeAll(bytes.NewReader(data))
			if err != nil || len(anim.Image) != 10 {
				t.Fatalf("the decoder should read 10 frames: %v", err)
			}

			largest, total, err := gifPixels(bytes.NewReader(data))
			if err != nil || largest != 100 || total != 1000 {
				t.Fatalf("gifPixels = %d, %d, %v, want 100, 1000", largest, total, err)
			}
			src := source(t, "a.gif", "image/gif", data)
			src.MaxPixels = 100
			err = NewImageCompressor(75).Compress(context.Background(), src, formatGIF, io.Discard)
			if !errors.Is(err, ErrTooManyPixels) {
				t.Fatalf("err = %v, want too many pixels", err)
			}
		})
	}
}

// What can't be walked to the end can't be counted, so it is refused.
func TestGIFUnknownOrTruncatedBlocksAreRefused(t *testing.T) {
	valid := animatedGIF(t, 10, 10, 2)
	cases := map[string][]byte{
		"unknown block":            gifWith(valid, []byte{0x42}),
		"unknown extension":        gifWith(valid, []byte{0x21, 0x02, 0x00}),
		"bad graphic control":      gifWith(valid, []byte{0x21, 0xF9, 0x03, 0, 0, 0, 0, 0}),
		"no trailer":               valid[:len(valid)-1],
		"cut inside a frame":       valid[:len(valid)-6],
		"cut inside an extension":  append(gifWith(valid, nil)[:13+3*256:13+3*256], 0x21, 0x01, 0x00),
		"no frames before the end": gifWith(valid, []byte{0x3B}),
		"frame outside the screen": gifWith(valid, []byte{0x2C, 0, 0, 0, 0, 0xFF, 0xFF, 0xFF, 0xFF, 0}),
	}
	for name, data := range cases {
		if largest, total, err := gifPixels(bytes.NewReader(data)); err == nil {
			t.Errorf("%s: gifPixels = %d, %d with no error", name, largest, total)
		}
	}
	if _, _, err := gifPixels(bytes.NewReader(valid)); err != nil {
		t.Errorf("a valid GIF: %v", err)
	}
}

// Whatever the decoder accepts, the walker must count the same way.
func FuzzGIFPixelsMatchesDecoder(f *testing.F) {
	var buf bytes.Buffer
	if err := gif.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		f.Fatal(err)
	}
	f.Add(buf.Bytes())
	f.Add(gifWith(buf.Bytes(), []byte{0x21, 0xFF, 0x00, 0x01, 'a', 0x00}))
	f.Add(gifWith(buf.Bytes(), []byte{0x21, 0xF9, 4, 1, 0, 0, 0, 0}))
	f.Fuzz(func(t *testing.T, data []byte) {
		// Huge screens would only make the decoder slow.
		cfg, err := gif.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width*cfg.Height > 1<<16 || len(data) > 1<<12 {
			return
		}
		anim, err := gif.DecodeAll(bytes.NewReader(data))
		if err != nil {
			return
		}
		var want int64
		for _, frame := range anim.Image {
			want += int64(frame.Rect.Dx()) * int64(frame.Rect.Dy())
		}
		if _, total, err := gifPixels(bytes.NewReader(data)); err != nil || total != want {
			t.Fatalf("gifPixels total = %d, %v, the decoder reads %d", total, err, want)
		}
	})
}
