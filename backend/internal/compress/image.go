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

	"github.com/gen2brain/avif"
	"github.com/gen2brain/webp"
)

var (
	formatJPEG = Format{ID: "jpeg", Ext: ".jpg", MIME: "image/jpeg", SourceExts: []string{".jpg", ".jpeg"}}
	formatPNG  = Format{ID: "png", Ext: ".png", MIME: "image/png", SourceExts: []string{".png"}}
	formatGIF  = Format{ID: "gif", Ext: ".gif", MIME: "image/gif", SourceExts: []string{".gif"}}
	formatWebP = Format{ID: "webp", Ext: ".webp", MIME: "image/webp", SourceExts: []string{".webp"}}
	formatAVIF = Format{ID: "avif", Ext: ".avif", MIME: "image/avif", SourceExts: []string{".avif"}}
)

// ImageCompressor re-encodes JPEG, PNG, GIF, WebP and AVIF images. JPEG, PNG
// and GIF use the standard library, WebP and AVIF use gen2brain's CGo-free
// libwebp and libaom builds (they switch to a native library if installed).
type ImageCompressor struct {
	quality int
}

// NewImageCompressor builds an image strategy. quality goes from 1 to 100 and
// applies to JPEG and WebP. AVIF reaches the same look at a lower number, so
// it uses quality-15.
func NewImageCompressor(quality int) *ImageCompressor {
	return &ImageCompressor{quality: quality}
}

func (c *ImageCompressor) avifQuality() int {
	return max(1, c.quality-15)
}

func (c *ImageCompressor) Supports(src Source) bool {
	switch src.MIME {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "image/avif":
		return true
	}
	switch src.Ext() {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif":
		return true
	}
	return false
}

func (c *ImageCompressor) Formats(Source) []Format {
	return []Format{formatJPEG, formatPNG, formatWebP, formatAVIF, formatGIF}
}

func (c *ImageCompressor) Compress(ctx context.Context, src Source, format Format, dst io.Writer) error {
	f, err := os.Open(src.Path)
	if err != nil {
		return err
	}
	defer f.Close()

	// Refuse huge images from their headers, before any pixel is allocated.
	if err := checkPixels(f, src, format); err != nil {
		return err
	}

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
		return jpeg.Encode(dst, flatten(img), &jpeg.Options{Quality: c.quality})
	case formatPNG.ID:
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		return enc.Encode(dst, img)
	case formatWebP.ID:
		return webp.Encode(dst, img, webp.Options{Quality: c.quality, Method: 4})
	case formatAVIF.ID:
		return avif.Encode(dst, img, avif.Options{Quality: c.avifQuality(), QualityAlpha: c.avifQuality(), Speed: 6})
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
