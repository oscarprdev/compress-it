package compress

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
)

var (
	formatJPEG = Format{ID: "jpeg", Ext: ".jpg", MIME: "image/jpeg", SourceExts: []string{".jpg", ".jpeg"}}
	formatPNG  = Format{ID: "png", Ext: ".png", MIME: "image/png", SourceExts: []string{".png"}}
	formatGIF  = Format{ID: "gif", Ext: ".gif", MIME: "image/gif", SourceExts: []string{".gif"}}
)

// ImageCompressor re-encodes JPEG, PNG and GIF images using only the Go
// standard library.
type ImageCompressor struct {
	jpegQuality int
}

// NewImageCompressor builds an image strategy. jpegQuality goes from 1 to 100.
func NewImageCompressor(jpegQuality int) *ImageCompressor {
	return &ImageCompressor{jpegQuality: jpegQuality}
}

func (c *ImageCompressor) Supports(src Source) bool {
	switch src.MIME {
	case "image/jpeg", "image/png", "image/gif":
		return true
	}
	switch src.Ext() {
	case ".jpg", ".jpeg", ".png", ".gif":
		return true
	}
	return false
}

func (c *ImageCompressor) Formats(Source) []Format {
	return []Format{formatJPEG, formatPNG, formatGIF}
}

func (c *ImageCompressor) Compress(ctx context.Context, src Source, format Format, dst io.Writer) error {
	f, err := os.Open(src.Path)
	if err != nil {
		return err
	}
	defer f.Close()

	// Keep GIF animations when staying in GIF.
	if format.ID == formatGIF.ID && src.MIME == "image/gif" {
		anim, err := gif.DecodeAll(f)
		if err != nil {
			return fmt.Errorf("decode gif: %w", err)
		}
		return gif.EncodeAll(dst, anim)
	}

	img, _, err := image.Decode(f)
	if err != nil {
		return fmt.Errorf("decode image: %w", err)
	}

	switch format.ID {
	case formatJPEG.ID:
		return jpeg.Encode(dst, flatten(img), &jpeg.Options{Quality: c.jpegQuality})
	case formatPNG.ID:
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		return enc.Encode(dst, img)
	case formatGIF.ID:
		return gif.Encode(dst, img, &gif.Options{NumColors: 256})
	}
	return fmt.Errorf("%w: %q", ErrUnsupportedFormat, format.ID)
}

// flatten paints the image over white, since JPEG has no transparency.
func flatten(img image.Image) image.Image {
	bounds := img.Bounds()
	out := image.NewRGBA(bounds)
	draw.Draw(out, bounds, &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(out, bounds, img, bounds.Min, draw.Over)
	return out
}
