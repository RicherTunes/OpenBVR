package vlc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// FindResult contains discovered VLC paths.
type FindResult struct {
	VLCPath  string
	CVLCPath string
}

// Options controls how VLC is located.
type Options struct {
	VLCValue string // user-supplied or config value: exe path or directory
}

// Find locates vlc.exe and (optionally) cvlc.exe.
func Find(opts Options) (FindResult, error) {
	var out FindResult

	exeName := "vlc"
	cvlcName := "cvlc"
	if runtime.GOOS == "windows" {
		exeName = "vlc.exe"
		cvlcName = "cvlc.exe"
	}

	resolve := func(v string) string {
		v = strings.TrimSpace(v)
		if v == "" {
			return ""
		}
		// If directory, append exe name.
		if st, err := os.Stat(v); err == nil && st.IsDir() {
			return filepath.Join(v, exeName)
		}
		// If it ends with a separator, treat as directory.
		if strings.HasSuffix(v, string(os.PathSeparator)) {
			return filepath.Join(strings.TrimRight(v, string(os.PathSeparator)), exeName)
		}
		return v
	}

	candidates := []string{}
	if opts.VLCValue != "" {
		candidates = append(candidates, resolve(opts.VLCValue))
	}

	// PATH
	if p, err := exec.LookPath(exeName); err == nil {
		candidates = append(candidates, p)
	}

	// Common Windows install locations
	if runtime.GOOS == "windows" {
		pf := os.Getenv("ProgramFiles")
		pfx86 := os.Getenv("ProgramFiles(x86)")
		if pf != "" {
			candidates = append(candidates, filepath.Join(pf, "VideoLAN", "VLC", exeName))
		}
		if pfx86 != "" {
			candidates = append(candidates, filepath.Join(pfx86, "VideoLAN", "VLC", exeName))
		}
		// Portable deps (Setup.ps1 installs here)
		if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
			depsRoot := filepath.Join(lad, "OpenBVR", "deps", "vlc")
			// Typical: deps\vlc\vlc-3.0.xx\vlc.exe
			glob := filepath.Join(depsRoot, "vlc-*", exeName)
			if hits, _ := filepath.Glob(glob); len(hits) > 0 {
				candidates = append(candidates, hits[0])
			}
			// Fallback: search a couple levels deep (cheap)
			glob2 := filepath.Join(depsRoot, "*", exeName)
			if hits, _ := filepath.Glob(glob2); len(hits) > 0 {
				candidates = append(candidates, hits[0])
			}
		}
	}

	for _, c := range candidates {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			out.VLCPath = c
			break
		}
	}
	if out.VLCPath == "" {
		return out, errors.New("vlc not found")
	}

	// cvlc usually lives next to vlc.exe
	cvlc := filepath.Join(filepath.Dir(out.VLCPath), cvlcName)
	if st, err := os.Stat(cvlc); err == nil && !st.IsDir() {
		out.CVLCPath = cvlc
	} else {
		// PATH fallback
		if p, err := exec.LookPath(cvlcName); err == nil {
			out.CVLCPath = p
		}
	}

	return out, nil
}

// ProbeResult is the outcome of a short, headless cvlc open attempt.
type ProbeResult struct {
	Success  bool
	Score    int
	Duration time.Duration
	ExitCode int
	Demux    string // "" means auto
	Log      string
}

// Probe attempts to open the given file with cvlc for runSeconds.
// It returns a best-effort heuristic success. It does not guarantee playback will be perfect.
func Probe(ctx context.Context, cvlcPath, file string, demux string, runSeconds int) (ProbeResult, error) {
	var r ProbeResult
	r.Demux = demux
	if cvlcPath == "" {
		return r, errors.New("cvlc path is empty")
	}
	if runSeconds <= 0 {
		runSeconds = 2
	}

	args := []string{
		"-I", "dummy",
		"--vout", "dummy",
		"--aout", "dummy",
		"--no-video-title-show",
		"--no-sub-autodetect-file",
		"--play-and-exit",
		"--run-time", fmt.Sprintf("%d", runSeconds),
		"-vv",
	}
	if demux != "" {
		args = append(args, "--demux="+demux)
	}
	args = append(args, file, "vlc://quit")

	start := time.Now()
	cmd := exec.CommandContext(ctx, cvlcPath, args...)
	outBytes, err := cmd.CombinedOutput()
	dur := time.Since(start)
	r.Duration = dur
	r.Log = string(outBytes)

	exitCode := 0
	if err != nil {
		// Extract exit code when possible
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exitCode = ee.ExitCode()
		} else {
			exitCode = 1
		}
	}
	r.ExitCode = exitCode

	outLower := strings.ToLower(r.Log)

	fatalPatterns := []string{
		"your input can't be opened",
		"vlc is unable to open",
		"cannot open",
		"cannot demux",
		"demux error",
		"no suitable decoder",
		"nothing to play",
		"failed to open",
		"access denied",
	}
	fatal := false
	for _, p := range fatalPatterns {
		if strings.Contains(outLower, p) {
			fatal = true
			break
		}
	}

	score := 0
	if !fatal {
		score++
	}
	if exitCode == 0 {
		score++
	}
	// If it stayed alive close to runSeconds, it's likely it actually opened something.
	// (We subtract a small tolerance so timing jitter doesn't tank the score.)
	if dur >= time.Duration((float64(runSeconds)-0.25)*float64(time.Second)) {
		score += 2
	}
	if strings.Contains(outLower, "using demux module") {
		score++
	}
	if strings.Contains(outLower, "decoder") {
		score++
	}
	if strings.Contains(outLower, "eof") || strings.Contains(outLower, "end of") {
		score++
	}
	r.Score = score

	r.Success = !fatal && score >= 3
	return r, nil
}

// Launch starts vlc to play the given file.
func Launch(vlcPath, file string, demux string, extraArgs []string) error {
	if vlcPath == "" {
		return errors.New("vlc path is empty")
	}
	args := []string{"--no-video-title-show", "--no-sub-autodetect-file"}
	if demux != "" {
		args = append(args, "--demux="+demux)
	}
	args = append(args, extraArgs...)
	args = append(args, file)

	cmd := exec.Command(vlcPath, args...)
	// Detach: do not inherit stdio by default.
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	return cmd.Start()
}

// DemuxCandidates returns a list of candidate demuxer names to try.
// The empty string means "auto".
func DemuxCandidates(container string, rawCodec string, preferH265 bool) []string {
	container = strings.ToLower(container)
	rawCodec = strings.ToLower(rawCodec)

	// Known containers: let VLC auto handle.
	if container != "unknown" && container != "ts" {
		return []string{""}
	}

	if container == "ts" {
		return []string{"", "mpegts", "ts"}
	}

	h264List := []string{"h264", "h26x"}
	h265List := []string{"hevc", "h265", "h26x"}
	tsList := []string{"mpegts", "ts"}

	dedup := func(in []string) []string {
		seen := map[string]bool{}
		out := make([]string, 0, len(in))
		for _, v := range in {
			key := v
			if !seen[key] {
				seen[key] = true
				out = append(out, v)
			}
		}
		return out
	}

	switch rawCodec {
	case "h264":
		return dedup(append([]string{"h264", "h26x", ""}, tsList...))
	case "hevc", "h265":
		return dedup(append([]string{"hevc", "h265", "h26x", ""}, tsList...))
	default:
		base := []string{""}
		if preferH265 {
			base = append(base, h265List...)
			base = append(base, h264List...)
		} else {
			base = append(base, h264List...)
			base = append(base, h265List...)
		}
		base = append(base, tsList...)
		return dedup(base)
	}
}
