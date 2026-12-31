package compress

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
)

// ErrTooManyPixels is returned for an image that would take too much memory to
// decode.
var ErrTooManyPixels = errors.New("image has too many pixels")

// gifBudget is how many times the cap the frames of a GIF animation may add up
// to: they take 1 byte per pixel, a decoded still takes 4.
const gifBudget = 4

// checkPixels reads only headers to decide whether decoding f stays under
// src.MaxPixels. It leaves f at the start.
func checkPixels(f *os.File, src Source, format Format) error {
	if src.MaxPixels <= 0 {
		return nil
	}
	cfg, kind, err := image.DecodeConfig(f)
	if err != nil {
		return fmt.Errorf("decode image: %w", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	// pixels is what gets allocated at 4 bytes per pixel.
	pixels := int64(cfg.Width) * int64(cfg.Height)

	switch kind {
	case "gif":
		largest, total, err := gifPixels(f)
		if err != nil {
			return fmt.Errorf("decode image: %w", err)
		}
		pixels = max(pixels, largest)
		// Every frame is decoded only when the animation stays a GIF.
		if format.ID == formatGIF.ID && total > src.MaxPixels*gifBudget {
			return ErrTooManyPixels
		}
	case "webp":
		// The WebP decoder allocates every frame of an animation at once.
		canvas, frames, err := webpFrames(f)
		if err != nil {
			return fmt.Errorf("decode image: %w", err)
		}
		pixels = max(pixels, canvas)
		if frames > 1 && pixels > src.MaxPixels/frames {
			return ErrTooManyPixels
		}
	case "avif":
		data, err := io.ReadAll(f)
		if err != nil {
			return err
		}
		pixels = max(pixels, largestBoxPixels(data))
	}
	if pixels > src.MaxPixels {
		return ErrTooManyPixels
	}
	_, err = f.Seek(0, io.SeekStart)
	return err
}

// errBadGIF is returned for a GIF that can't be walked to its trailer.
var errBadGIF = errors.New("gif: unknown or truncated block")

// gifPixels walks the blocks of a GIF without decompressing them, and returns
// the pixels of its largest frame and of all frames together.
//
// It reads every block the way image/gif does, not the way the size bytes
// suggest: where the two disagree, a walker of its own would count other frames
// than the ones decoded. Anything it can't follow is an error, never a count.
func gifPixels(r io.Reader) (largest, total int64, err error) {
	br := bufio.NewReader(r)
	read := func(n int) ([]byte, error) {
		b := make([]byte, n)
		if _, err := io.ReadFull(br, b); err != nil {
			return nil, errBadGIF
		}
		return b, nil
	}
	skip := func(n int) error {
		if _, err := br.Discard(n); err != nil {
			return errBadGIF
		}
		return nil
	}
	colorTable := func(packed byte) error {
		if packed&0x80 == 0 {
			return nil
		}
		return skip(3 << (packed&7 + 1))
	}
	subBlocks := func() error {
		for {
			n, err := br.ReadByte()
			if err != nil {
				return errBadGIF
			}
			if n == 0 {
				return nil
			}
			if err := skip(int(n)); err != nil {
				return err
			}
		}
	}
	extension := func() error {
		label, err := br.ReadByte()
		if err != nil {
			return errBadGIF
		}
		switch label {
		case 0x01: // plain text: 13 bytes, whatever the size byte says
			if err := skip(13); err != nil {
				return err
			}
		case 0xF9: // graphic control: a fixed block of its own
			d, err := read(6)
			if err != nil || d[0] != 4 || d[5] != 0 {
				return errBadGIF
			}
			return nil
		case 0xFE: // comment
		case 0xFF: // application: data sub-blocks follow even a size of 0
			n, err := br.ReadByte()
			if err != nil {
				return errBadGIF
			}
			if err := skip(int(n)); err != nil {
				return err
			}
		default:
			return errBadGIF
		}
		return subBlocks()
	}

	header, err := read(13) // signature and logical screen descriptor
	if err != nil {
		return 0, 0, err
	}
	if v := string(header[:6]); v != "GIF87a" && v != "GIF89a" {
		return 0, 0, errBadGIF
	}
	uint16At := func(b []byte, i int) int64 { return int64(binary.LittleEndian.Uint16(b[i:])) }
	screenW, screenH := uint16At(header, 6), uint16At(header, 8)
	globalTable := header[10]&0x80 != 0
	if err := colorTable(header[10]); err != nil {
		return 0, 0, err
	}

	frame := func() error {
		d, err := read(9)
		if err != nil {
			return err
		}
		w, h := uint16At(d, 4), uint16At(d, 6)
		if uint16At(d, 0)+w > screenW || uint16At(d, 2)+h > screenH || (!globalTable && d[8]&0x80 == 0) {
			return errBadGIF
		}
		largest, total = max(largest, w*h), total+w*h
		if err := colorTable(d[8]); err != nil {
			return err
		}
		if bits, err := br.ReadByte(); err != nil || bits < 2 || bits > 8 { // LZW code size
			return errBadGIF
		}
		return subBlocks()
	}

	for frames := 0; ; {
		kind, err := br.ReadByte()
		if err != nil {
			return 0, 0, errBadGIF
		}
		switch kind {
		case 0x21:
			err = extension()
		case 0x2C:
			frames++
			err = frame()
		case 0x3B: // trailer: the decoder ignores what follows
			if frames == 0 {
				return 0, 0, errBadGIF
			}
			return largest, total, nil
		default:
			return 0, 0, errBadGIF
		}
		if err != nil {
			return 0, 0, err
		}
	}
}

// webpFrames reads the chunk headers of a WebP file and returns the canvas size
// declared by VP8X (0 when there is none) and the number of animation frames.
func webpFrames(r io.ReadSeeker) (canvas, frames int64, err error) {
	if _, err := r.Seek(12, io.SeekStart); err != nil { // "RIFF", size, "WEBP"
		return 0, 0, err
	}
	header := make([]byte, 8)
	for {
		if _, err := io.ReadFull(r, header); err != nil {
			return canvas, frames, nil // end of file
		}
		size := int64(binary.LittleEndian.Uint32(header[4:]))
		size += size % 2 // chunks are padded to an even length
		switch string(header[:4]) {
		case "ANMF":
			frames++
		case "VP8X":
			d := make([]byte, 10)
			if _, err := io.ReadFull(r, d); err != nil {
				return 0, 0, err
			}
			uint24 := func(b []byte) int64 { return int64(b[0]) | int64(b[1])<<8 | int64(b[2])<<16 }
			canvas = (uint24(d[4:]) + 1) * (uint24(d[7:]) + 1)
			size -= 10
		}
		if _, err := r.Seek(size, io.SeekCurrent); err != nil {
			return 0, 0, err
		}
	}
}

// largestBoxPixels returns the biggest size declared by an image property
// (ispe) or a track header (tkhd) of an AVIF file.
func largestBoxPixels(data []byte) int64 {
	var largest int64
	var walk func([]byte)
	walk = func(b []byte) {
		for len(b) >= 8 {
			size, header := uint64(binary.BigEndian.Uint32(b)), uint64(8)
			switch {
			case size == 1 && len(b) >= 16:
				size, header = binary.BigEndian.Uint64(b[8:]), 16
			case size == 0:
				size = uint64(len(b))
			}
			if size < header || size > uint64(len(b)) {
				return
			}
			payload := b[header:size]
			switch string(b[4:8]) {
			case "meta":
				if len(payload) >= 4 {
					walk(payload[4:]) // past version and flags
				}
			case "iprp", "ipco", "moov", "trak":
				walk(payload)
			case "ispe":
				if len(payload) >= 12 {
					largest = max(largest, int64(binary.BigEndian.Uint32(payload[4:]))*int64(binary.BigEndian.Uint32(payload[8:])))
				}
			case "tkhd":
				// Width and height close the box, as 16.16 fixed point.
				if n := len(payload); n >= 8 {
					largest = max(largest, int64(binary.BigEndian.Uint32(payload[n-8:])>>16)*int64(binary.BigEndian.Uint32(payload[n-4:])>>16))
				}
			}
			b = b[size:]
		}
	}
	walk(data)
	return largest
}
