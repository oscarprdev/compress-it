package compress

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color/palette"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gen2brain/avif"
	"github.com/gen2brain/webp"
)

// source writes data to a temp file and describes it like an upload.
func source(t *testing.T, name, mime string, data []byte) Source {
	t.Helper()
	path := filepath.Join(t.TempDir(), "upload")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return Source{Name: name, MIME: mime, Size: int64(len(data)), Path: path}
}

func encoded(t *testing.T, encode func(io.Writer, image.Image) error, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func animatedGIF(t *testing.T, w, h, frames int) []byte {
	t.Helper()
	anim := &gif.GIF{}
	for i := 0; i < frames; i++ {
		anim.Image = append(anim.Image, image.NewPaletted(image.Rect(0, 0, w, h), palette.Plan9))
		anim.Delay = append(anim.Delay, 1)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, anim); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// animatedWebP builds the container only: the cap must be applied before any
// frame is decoded.
func animatedWebP(w, h, frames int) []byte {
	chunk := func(id string, payload []byte) []byte {
		out := append([]byte(id), binary.LittleEndian.AppendUint32(nil, uint32(len(payload)))...)
		out = append(out, payload...)
		if len(payload)%2 == 1 {
			out = append(out, 0)
		}
		return out
	}
	vp8x := make([]byte, 10)
	vp8x[0] = 0x02 // animation
	putUint24 := func(b []byte, v int) { b[0], b[1], b[2] = byte(v), byte(v>>8), byte(v>>16) }
	putUint24(vp8x[4:], w-1)
	putUint24(vp8x[7:], h-1)
	body := append([]byte("WEBP"), chunk("VP8X", vp8x)...)
	body = append(body, chunk("ANIM", make([]byte, 6))...)
	for i := 0; i < frames; i++ {
		body = append(body, chunk("ANMF", make([]byte, 17))...)
	}
	return append(append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...), body...)
}

func TestImagePixelCap(t *testing.T) {
	pngBytes := func(w, h int) []byte { return encoded(t, png.Encode, w, h) }
	webpBytes := encoded(t, func(w io.Writer, m image.Image) error { return webp.Encode(w, m) }, 40, 40)
	avifBytes := encoded(t, func(w io.Writer, m image.Image) error { return avif.Encode(w, m) }, 40, 40)

	cases := []struct {
		name   string
		src    Source
		format Format
		max    int64
		tooBig bool
	}{
		{"png under the cap", source(t, "a.png", "image/png", pngBytes(10, 10)), formatPNG, 100, false},
		{"png over the cap", source(t, "a.png", "image/png", pngBytes(11, 10)), formatPNG, 100, true},
		{"png without a cap", source(t, "a.png", "image/png", pngBytes(11, 10)), formatPNG, 0, false},
		{"webp over the cap", source(t, "a.webp", "image/webp", webpBytes), formatPNG, 100, true},
		{"webp under the cap", source(t, "a.webp", "image/webp", webpBytes), formatPNG, 1600, false},
		{"avif over the cap", source(t, "a.avif", "image/avif", avifBytes), formatPNG, 100, true},
		{"avif under the cap", source(t, "a.avif", "image/avif", avifBytes), formatPNG, 1600, false},
		// GIF frames take 1 byte per pixel, so an animation may hold 4 times the cap.
		{"gif frames within budget", source(t, "a.gif", "image/gif", animatedGIF(t, 10, 10, 4)), formatGIF, 100, false},
		{"gif frames over budget", source(t, "a.gif", "image/gif", animatedGIF(t, 10, 10, 5)), formatGIF, 100, true},
		// Only the first frame is decoded when leaving GIF.
		{"gif to png decodes one frame", source(t, "a.gif", "image/gif", animatedGIF(t, 10, 10, 5)), formatPNG, 100, false},
		// Every WebP frame is decoded, whatever the output.
		{"animated webp frames add up", source(t, "a.webp", "image/webp", animatedWebP(10, 10, 2)), formatPNG, 100, true},
	}
	c := NewImageCompressor(75)
	for _, tc := range cases {
		src := tc.src
		src.MaxPixels = tc.max
		err := c.Compress(context.Background(), src, tc.format, io.Discard)
		if got := errors.Is(err, ErrTooManyPixels); got != tc.tooBig {
			t.Errorf("%s: err = %v, want too many pixels %v", tc.name, err, tc.tooBig)
		} else if !tc.tooBig && err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

// The size is read from the first bytes only, so it must work on files far
// bigger than what gets read.
func TestPixelCapReadsLargeFiles(t *testing.T) {
	noise := image.NewNRGBA(image.Rect(0, 0, 600, 400))
	rand.New(rand.NewSource(1)).Read(noise.Pix)
	for name, encode := range map[string]func(io.Writer) error{
		"a.webp": func(w io.Writer) error { return webp.Encode(w, noise) },
		"a.avif": func(w io.Writer) error { return avif.Encode(w, noise, avif.Options{Quality: 90, Speed: 10}) },
		"a.jpg":  func(w io.Writer) error { return jpeg.Encode(w, noise, nil) },
	} {
		var buf bytes.Buffer
		if err := encode(&buf); err != nil {
			t.Fatal(err)
		}
		src := source(t, name, "", buf.Bytes())
		src.MaxPixels = 600 * 400
		if err := NewImageCompressor(75).Compress(context.Background(), src, formatPNG, io.Discard); err != nil {
			t.Errorf("%s (%d bytes) at the cap: %v", name, buf.Len(), err)
		}
		src.MaxPixels--
		if err := NewImageCompressor(75).Compress(context.Background(), src, formatPNG, io.Discard); !errors.Is(err, ErrTooManyPixels) {
			t.Errorf("%s over the cap: %v", name, err)
		}
	}
}

// An animated AVIF keeps its size in the track header, which the still image
// properties can understate.
func TestAVIFSizeIncludesTracks(t *testing.T) {
	box := func(typ string, payload ...[]byte) []byte {
		body := bytes.Join(payload, nil)
		out := binary.BigEndian.AppendUint32(nil, uint32(8+len(body)))
		return append(append(out, typ...), body...)
	}
	u32 := func(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
	ispe := box("ispe", u32(0), u32(10), u32(10))
	meta := box("meta", u32(0), box("iprp", box("ipco", ispe)))
	// A version 0 tkhd ends with width and height as 16.16 fixed point.
	tkhd := box("tkhd", make([]byte, 76), u32(5000<<16), u32(4000<<16))
	data := bytes.Join([][]byte{box("ftyp", []byte("avis")), meta, box("moov", box("trak", tkhd))}, nil)

	if got := largestBoxPixels(data); got != 5000*4000 {
		t.Fatalf("largestBoxPixels = %d, want %d", got, 5000*4000)
	}
}

func ffmpegPath(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	return path
}

// A playlist is a small upload that makes ffmpeg open other files, such as
// somebody else's upload sitting in the same temp directory.
func TestMediaRefusesPlaylists(t *testing.T) {
	ffmpeg := ffmpegPath(t)
	src := source(t, "a.wav", "audio/wav", []byte("ffconcat version 1.0\nfile secret.wav\n"))
	secret := filepath.Join(filepath.Dir(src.Path), "secret.wav")
	if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "sine=duration=1", secret).CombinedOutput(); err != nil {
		t.Fatalf("make secret: %v %s", err, out)
	}

	var out bytes.Buffer
	err := NewMediaCompressor(ffmpeg).Compress(context.Background(), src, audioFormats[0].Format, &out)
	if err == nil {
		t.Fatalf("ffmpeg read a file the upload pointed at (%d bytes out)", out.Len())
	}
}

func TestMediaStillCompressesRealAudio(t *testing.T) {
	ffmpeg := ffmpegPath(t)
	wav := filepath.Join(t.TempDir(), "tone.wav")
	if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "sine=duration=1", wav).CombinedOutput(); err != nil {
		t.Fatalf("make tone: %v %s", err, out)
	}
	data, err := os.ReadFile(wav)
	if err != nil {
		t.Fatal(err)
	}
	src := source(t, "tone.wav", "audio/wav", data)
	src.MaxPixels = 100
	var out bytes.Buffer
	if err := NewMediaCompressor(ffmpeg).Compress(context.Background(), src, audioFormats[0].Format, &out); err != nil || out.Len() == 0 {
		t.Fatalf("compress: %v, %d bytes", err, out.Len())
	}
}

// The context ending must kill ffmpeg, even when something it started still
// holds its output open.
func TestMediaKillsFFmpegWhenTimeIsUp(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	fake := filepath.Join(dir, "ffmpeg")
	script := "#!/bin/sh\necho $$ > " + pidFile + "\nsleep 30 &\nwait\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	start := time.Now()
	err := NewMediaCompressor(fake).Compress(ctx, source(t, "a.wav", "audio/wav", []byte("x")), audioFormats[0].Format, io.Discard)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the deadline", err)
	}
	if took := time.Since(start); took > 15*time.Second {
		t.Fatalf("took %s to give up", took)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	if err := syscall.Kill(pid, 0); err == nil {
		t.Fatalf("process %d is still running", pid)
	}
}

func TestArchiveStopsWhenTimeIsUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := NewArchiveCompressor(9).Compress(ctx, source(t, "a.txt", "text/plain", []byte("hello")), formatGzip, io.Discard)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
}
