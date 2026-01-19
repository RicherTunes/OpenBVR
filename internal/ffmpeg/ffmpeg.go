package ffmpeg

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// FindResult contains discovered ffmpeg/ffprobe paths.
type FindResult struct {
	FFmpegPath  string
	FFprobePath string
}

// Options controls how FFmpeg is located.
type Options struct {
	FFmpegValue  string
	FFprobeValue string
}

// Find locates ffmpeg and ffprobe (optional).
func Find(opts Options) (FindResult, error) {
	var out FindResult

	ffmpegExe := "ffmpeg"
	ffprobeExe := "ffprobe"
	if runtime.GOOS == "windows" {
		ffmpegExe = "ffmpeg.exe"
		ffprobeExe = "ffprobe.exe"
	}

	resolve := func(v string, exeName string) string {
		v = strings.TrimSpace(v)
		if v == "" {
			return ""
		}
		if st, err := os.Stat(v); err == nil && st.IsDir() {
			return filepath.Join(v, exeName)
		}
		if strings.HasSuffix(v, string(os.PathSeparator)) {
			return filepath.Join(strings.TrimRight(v, string(os.PathSeparator)), exeName)
		}
		return v
	}

	cands := []string{}
	if opts.FFmpegValue != "" {
		cands = append(cands, resolve(opts.FFmpegValue, ffmpegExe))
	}
	if p, err := exec.LookPath(ffmpegExe); err == nil {
		cands = append(cands, p)
	}

	// Portable deps (Setup.ps1 installs here)
	if runtime.GOOS == "windows" {
		if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
			depsRoot := filepath.Join(lad, "OpenBVR", "deps", "ffmpeg")
			// Typical: deps\ffmpeg\ffmpeg-...\bin\ffmpeg.exe
			glob := filepath.Join(depsRoot, "*", "bin", ffmpegExe)
			if hits, _ := filepath.Glob(glob); len(hits) > 0 {
				cands = append(cands, hits[0])
			}
			glob2 := filepath.Join(depsRoot, "*", ffmpegExe)
			if hits, _ := filepath.Glob(glob2); len(hits) > 0 {
				cands = append(cands, hits[0])
			}
		}
	}

	for _, c := range cands {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			out.FFmpegPath = c
			break
		}
	}
	if out.FFmpegPath == "" {
		return out, errors.New("ffmpeg not found")
	}

	// ffprobe (optional)
	probeCands := []string{}
	if opts.FFprobeValue != "" {
		probeCands = append(probeCands, resolve(opts.FFprobeValue, ffprobeExe))
	}
	// Try next to ffmpeg
	probeCands = append(probeCands, filepath.Join(filepath.Dir(out.FFmpegPath), ffprobeExe))
	if runtime.GOOS == "windows" {
		probeCands = append(probeCands, filepath.Join(filepath.Dir(out.FFmpegPath), "ffprobe.exe"))
	}
	if p, err := exec.LookPath(ffprobeExe); err == nil {
		probeCands = append(probeCands, p)
	}
	for _, c := range probeCands {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			out.FFprobePath = c
			break
		}
	}

	return out, nil
}

// RunResult contains an ffmpeg invocation outcome.
type RunResult struct {
	Args     []string
	Duration time.Duration
	ExitCode int
	Output   string
}

// Run executes ffmpeg and returns combined output.
func Run(ffmpegPath string, args []string) (RunResult, error) {
	var r RunResult
	r.Args = append([]string{}, args...)
	if ffmpegPath == "" {
		return r, errors.New("ffmpeg path is empty")
	}
	start := time.Now()
	cmd := exec.Command(ffmpegPath, args...)
	outBytes, err := cmd.CombinedOutput()
	r.Duration = time.Since(start)
	r.Output = string(outBytes)
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			r.ExitCode = ee.ExitCode()
		} else {
			r.ExitCode = 1
		}
		return r, err
	}
	r.ExitCode = 0
	return r, nil
}

// OutputExt returns the file extension for a requested format.
func OutputExt(format string) (string, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	switch format {
	case "mp4":
		return ".mp4", nil
	case "mkv":
		return ".mkv", nil
	case "auto", "":
		return "", nil
	default:
		return "", fmt.Errorf("unknown output format: %s", format)
	}
}
