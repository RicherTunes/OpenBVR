package ffmpeg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ConvertOptions controls FFmpeg salvage behavior.
type ConvertOptions struct {
	InputPath   string
	PreferOrder []string // e.g. ["mp4", "mkv"]
	OutputMP4   string
	OutputMKV   string
	RawCodec    string // "h264", "hevc", or "unknown"
	AssumeFPS   float64
	NoTranscode bool
	Debug       bool
	Timeout     time.Duration
}

// AttemptResult records one FFmpeg attempt.
type AttemptResult struct {
	Name     string
	Args     []string
	Output   string
	Duration time.Duration
	ExitCode int
	Log      string
	Success  bool
}

// ConvertBestEffort tries a series of FFmpeg strategies (remux/copy first, optional transcode last)
// and returns the first successful output path.
func ConvertBestEffort(ffmpegPath string, opts ConvertOptions) (string, []AttemptResult, error) {
	if ffmpegPath == "" {
		return "", nil, errors.New("ffmpeg path is empty")
	}
	if opts.InputPath == "" {
		return "", nil, errors.New("input path is empty")
	}
	if len(opts.PreferOrder) == 0 {
		opts.PreferOrder = []string{"mp4", "mkv"}
	}
	if opts.AssumeFPS <= 0 {
		opts.AssumeFPS = 30
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 2 * time.Minute
	}

	// Make sure output dirs exist
	for _, p := range []string{opts.OutputMP4, opts.OutputMKV} {
		if p == "" {
			continue
		}
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
	}

	raw := strings.ToLower(opts.RawCodec)
	inputVariants := buildInputVariants(opts.InputPath, raw, opts.AssumeFPS)

	results := make([]AttemptResult, 0, 8)

	runAttempt := func(name string, args []string, outPath string) AttemptResult {
		ctx, cancel := context.WithTimeout(context.Background(), opts.Timeout)
		defer cancel()
		start := time.Now()
		r := AttemptResult{Name: name, Args: append([]string{}, args...), Output: outPath}
		res, err := runWithContext(ctx, ffmpegPath, args)
		r.Duration = time.Since(start)
		r.ExitCode = res.ExitCode
		r.Log = res.Output
		r.Success = (err == nil)
		if !r.Success {
			// Clean partial output
			_ = os.Remove(outPath)
		}
		return r
	}

	// Try formats in order.
	for _, fmtName := range opts.PreferOrder {
		fmtName = strings.ToLower(strings.TrimSpace(fmtName))
		switch fmtName {
		case "mp4":
			if opts.OutputMP4 == "" {
				continue
			}
			// 1) Remux/copy to MP4 (video+optional audio only)
			for i, inArgs := range inputVariants {
				outPath := opts.OutputMP4
				args := append([]string{}, baseArgs()...)
				args = append(args, inArgs...)
				args = append(args,
					"-map", "0:v:0",
					"-map", "0:a?",
					"-c", "copy",
					"-ignore_unknown",
					"-movflags", "+faststart",
					outPath,
				)
				name := fmt.Sprintf("remux_mp4_copy[%d]", i)
				r := runAttempt(name, args, outPath)
				results = append(results, r)
				if r.Success {
					return outPath, results, nil
				}
			}
			// 2) Optional transcode to MP4 (last resort)
			if !opts.NoTranscode {
				for i, inArgs := range inputVariants {
					outPath := opts.OutputMP4
					args := append([]string{}, baseArgs()...)
					args = append(args, inArgs...)
					args = append(args,
						"-map", "0:v:0",
						"-map", "0:a?",
						"-c:v", "libx264",
						"-preset", "veryfast",
						"-crf", "23",
						"-pix_fmt", "yuv420p",
						"-c:a", "aac",
						"-b:a", "128k",
						"-ignore_unknown",
						"-movflags", "+faststart",
						outPath,
					)
					name := fmt.Sprintf("transcode_mp4_x264[%d]", i)
					r := runAttempt(name, args, outPath)
					results = append(results, r)
					if r.Success {
						return outPath, results, nil
					}
				}
			}

		case "mkv":
			if opts.OutputMKV == "" {
				continue
			}
			// 1) Remux/copy to MKV (very forgiving)
			for i, inArgs := range inputVariants {
				outPath := opts.OutputMKV
				args := append([]string{}, baseArgs()...)
				args = append(args, inArgs...)
				args = append(args,
					"-map", "0:v:0",
					"-map", "0:a?",
					"-c", "copy",
					"-ignore_unknown",
					outPath,
				)
				name := fmt.Sprintf("remux_mkv_copy[%d]", i)
				r := runAttempt(name, args, outPath)
				results = append(results, r)
				if r.Success {
					return outPath, results, nil
				}
			}
			// We generally don't transcode to MKV; MP4 transcode gives maximum compatibility.
		default:
			// ignore unknown
		}
	}

	return "", results, errors.New("all ffmpeg conversion attempts failed")
}

func baseArgs() []string {
	return []string{"-hide_banner", "-nostdin", "-y", "-loglevel", "error"}
}

func buildInputVariants(inputPath string, rawCodec string, assumeFPS float64) [][]string {
	fps := strconv.FormatFloat(assumeFPS, 'f', -1, 64)
	variants := make([][]string, 0, 4)

	// 1) Auto-detect
	variants = append(variants, []string{"-i", inputPath})

	// 2) Generate timestamps + auto
	variants = append(variants, []string{"-fflags", "+genpts", "-i", inputPath})

	// 3) Forced raw format (best effort)
	switch rawCodec {
	case "h264":
		variants = append(variants, []string{"-r", fps, "-f", "h264", "-fflags", "+genpts", "-i", inputPath})
	case "hevc", "h265":
		variants = append(variants, []string{"-r", fps, "-f", "hevc", "-fflags", "+genpts", "-i", inputPath})
	}

	// 4) MPEG-TS forced (sometimes .bvr behaves like TS)
	variants = append(variants, []string{"-f", "mpegts", "-fflags", "+genpts", "-i", inputPath})

	return variants
}

// runWithContext runs ffmpeg with context and returns RunResult.
func runWithContext(ctx context.Context, ffmpegPath string, args []string) (RunResult, error) {
	start := time.Now()
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	out, err := cmd.CombinedOutput()
	dur := time.Since(start)

	r := RunResult{Args: append([]string{}, args...), Duration: dur, Output: string(out), ExitCode: 0}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			r.ExitCode = ee.ExitCode()
		} else {
			r.ExitCode = 1
		}
		return r, err
	}
	return r, nil
}
