package compress

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type mediaFormat struct {
	Format
	args []string
}

var (
	videoFormats = []mediaFormat{
		{
			Format: Format{ID: "mp4", Ext: ".mp4", MIME: "video/mp4", SourceExts: []string{".mp4", ".m4v"}},
			args: []string{
				"-c:v", "libx264", "-preset", "medium", "-crf", "28", "-pix_fmt", "yuv420p",
				"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
				"-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart",
			},
		},
		{
			Format: Format{ID: "webm", Ext: ".webm", MIME: "video/webm", SourceExts: []string{".webm"}},
			args: []string{
				"-c:v", "libvpx-vp9", "-crf", "36", "-b:v", "0", "-row-mt", "1", "-deadline", "good", "-cpu-used", "4",
				"-c:a", "libopus", "-b:a", "96k",
			},
		},
	}
	audioFormats = []mediaFormat{
		{
			Format: Format{ID: "mp3", Ext: ".mp3", MIME: "audio/mpeg", SourceExts: []string{".mp3"}},
			args:   []string{"-vn", "-c:a", "libmp3lame", "-b:a", "128k"},
		},
		{
			Format: Format{ID: "m4a", Ext: ".m4a", MIME: "audio/mp4", SourceExts: []string{".m4a", ".aac"}},
			args:   []string{"-vn", "-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart"},
		},
		{
			Format: Format{ID: "ogg", Ext: ".ogg", MIME: "audio/ogg", SourceExts: []string{".ogg", ".opus"}},
			args:   []string{"-vn", "-c:a", "libopus", "-b:a", "96k"},
		},
	}
)

var (
	videoExts = []string{".mp4", ".m4v", ".mov", ".webm", ".mkv", ".avi", ".wmv", ".flv", ".mpeg", ".mpg", ".3gp"}
	audioExts = []string{".mp3", ".wav", ".flac", ".aac", ".m4a", ".ogg", ".opus", ".aiff", ".aif", ".wma"}
)

// demuxers are the containers ffmpeg may read. Playlist formats (concat, HLS,
// DASH) are left out on purpose: they make ffmpeg open other files.
const demuxers = "mov,matroska,webm,avi,asf,flv,mpeg,mpegts,mpegvideo,m4v,h264,hevc," +
	"mp3,wav,w64,flac,aac,ac3,eac3,ogg,aiff,amr,caf"

// waitDelay is how long a killed ffmpeg has to let go of its output.
const waitDelay = 5 * time.Second

// MediaCompressor transcodes video and audio with ffmpeg.
type MediaCompressor struct {
	ffmpeg string
}

// NewMediaCompressor builds a media strategy that runs the ffmpeg binary at
// ffmpegPath.
func NewMediaCompressor(ffmpegPath string) *MediaCompressor {
	return &MediaCompressor{ffmpeg: ffmpegPath}
}

func isVideo(src Source) bool {
	return strings.HasPrefix(src.MIME, "video/") || contains(videoExts, src.Ext())
}

func isAudio(src Source) bool {
	return strings.HasPrefix(src.MIME, "audio/") || contains(audioExts, src.Ext())
}

func (c *MediaCompressor) Supports(src Source) bool {
	return isVideo(src) || isAudio(src)
}

func (c *MediaCompressor) options(src Source) []mediaFormat {
	if isVideo(src) {
		// A video can also be turned into audio only.
		return append(append([]mediaFormat{}, videoFormats...), audioFormats[:2]...)
	}
	if isAudio(src) {
		return audioFormats
	}
	return nil
}

func (c *MediaCompressor) Formats(src Source) []Format {
	opts := c.options(src)
	formats := make([]Format, 0, len(opts))
	for _, o := range opts {
		formats = append(formats, o.Format)
	}
	return formats
}

func (c *MediaCompressor) Compress(ctx context.Context, src Source, format Format, dst io.Writer) error {
	var chosen *mediaFormat
	for _, o := range c.options(src) {
		if o.ID == format.ID {
			chosen = &o
			break
		}
	}
	if chosen == nil {
		return fmt.Errorf("%w: %q", ErrUnsupportedFormat, format.ID)
	}

	// ffmpeg needs a real file with the right extension to pick the muxer
	// and to seek back (e.g. MP4 faststart).
	tmp, err := os.CreateTemp("", "compress-media-*"+format.Ext)
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)

	// The options before -i restrict what the upload can make ffmpeg do.
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-protocol_whitelist", "file", "-format_whitelist", demuxers}
	if src.MaxPixels > 0 {
		args = append(args, "-max_pixels", strconv.FormatInt(src.MaxPixels, 10))
	}
	args = append(append(args, "-i", src.Path), chosen.args...)
	args = append(args, tmpPath)

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, c.ffmpeg, args...)
	cmd.Stderr = &stderr
	cmd.WaitDelay = waitDelay
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("ffmpeg: %w", ctx.Err())
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("ffmpeg: %s", lastLine(msg))
	}

	out, err := os.Open(tmpPath)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(dst, out)
	return err
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func lastLine(s string) string {
	lines := strings.Split(s, "\n")
	return lines[len(lines)-1]
}
