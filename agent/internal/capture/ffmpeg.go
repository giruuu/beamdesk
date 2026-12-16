package capture

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"

	"github.com/giruuu/beamdesk/agent/internal/preflight"
)

// FFmpegSource captures the screen using ffmpeg and streams H.264 NAL units.
type FFmpegSource struct {
	fps  int
	path string
}

// NewFFmpegSource creates an FFmpegSource configured for the given frame rate.
func NewFFmpegSource(fps int) *FFmpegSource {
	return NewFFmpegSourceWithPath(fps, "")
}

func NewFFmpegSourceWithPath(fps int, ffmpegPath string) *FFmpegSource {
	if fps <= 0 {
		fps = 60
	}
	return &FFmpegSource{fps: fps, path: ffmpegPath}
}

func ffmpegArgs(goos string, fps int) ([]string, error) {
	fpsStr := strconv.Itoa(fps)

	switch goos {
	case "darwin":
		return []string{
			"-f", "avfoundation",
			"-framerate", fpsStr,
			"-capture_cursor", "1",
			"-i", "Capture screen 0:none",
			"-vf", "scale='min(1280,iw)':-2",
			"-c:v", "h264_videotoolbox",
			"-realtime", "1",
			"-profile:v", "baseline",
			"-level", "4.2",
			"-b:v", "2500k",
			"-maxrate", "3000k",
			"-pix_fmt", "yuv420p",
			"-fps_mode", "cfr",
			"-r", fpsStr,
			"-g", fpsStr,
			"-f", "h264",
			"-",
		}, nil
	case "windows":
		return []string{
			"-f", "gdigrab",
			"-framerate", fpsStr,
			"-i", "desktop",
			"-vf", "scale='min(1280,iw)':-2",
			"-c:v", "libx264",
			"-preset", "ultrafast",
			"-profile:v", "baseline",
			"-level", "4.2",
			"-tune", "zerolatency",
			"-crf", "26",
			"-maxrate", "3000k",
			"-bufsize", "3000k",
			"-x264-params", "repeat-headers=1:slices=1:sliced-threads=0",
			"-pix_fmt", "yuv420p",
			"-fps_mode", "cfr",
			"-r", fpsStr,
			"-g", fpsStr,
			"-f", "h264",
			"-",
		}, nil
	default:
		return nil, fmt.Errorf("unsupported OS for FFmpegSource: %s", goos)
	}
}

// Start spawns ffmpeg and returns a channel emitting complete H.264 NAL units
// (without Annex-B start codes) until ctx is cancelled or ffmpeg exits.
func (s *FFmpegSource) Start(ctx context.Context) (<-chan []byte, error) {
	path := s.path
	if path == "" {
		path = preflight.FindFFmpeg()
	} else {
		path = preflight.ResolveFFmpeg(path)
	}
	if path == "" {
		return nil, fmt.Errorf("FFmpeg was not found. %s", preflight.InstallHint)
	}
	args, err := ffmpegArgs(runtime.GOOS, s.fps)
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stderr = os.Stderr
	cmd.WaitDelay = 500 * time.Millisecond
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start ffmpeg: %w", err)
	}

	ch := make(chan []byte, 64)
	go streamNALUnits(ctx, stdout, ch, func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})

	return ch, nil
}

func streamNALUnits(ctx context.Context, r io.Reader, ch chan<- []byte, cleanup func()) {
	defer close(ch)
	if cleanup != nil {
		defer cleanup()
	}

	readBuf := make([]byte, 32*1024)
	var buf []byte

	emit := func(nal []byte) bool {
		if len(nal) == 0 {
			return true
		}
		cp := make([]byte, len(nal))
		copy(cp, nal)
		select {
		case ch <- cp:
			return true
		case <-ctx.Done():
			return false
		}
	}

	for {
		n, err := r.Read(readBuf)
		if n > 0 {
			buf = append(buf, readBuf[:n]...)

			pos, scLen := findStartCode(buf, 0)
			if pos == -1 {
				// Keep up to 3 trailing bytes in case a start code is split across reads.
				if len(buf) > 3 {
					buf = append(buf[:0], buf[len(buf)-3:]...)
				}
			} else {
				for {
					payloadStart := pos + scLen
					nextPos, nextLen := findStartCode(buf, payloadStart)
					if nextPos == -1 {
						break
					}
					if !emit(buf[payloadStart:nextPos]) {
						return
					}
					pos, scLen = nextPos, nextLen
				}
				// Retain from the current start code onward until the next start code or EOF.
				remaining := len(buf) - pos
				copy(buf, buf[pos:])
				buf = buf[:remaining]
			}
		}

		if err != nil {
			if err == io.EOF {
				pos, scLen := findStartCode(buf, 0)
				if pos != -1 && pos+scLen < len(buf) {
					emit(buf[pos+scLen:])
				}
			}
			return
		}
	}
}
