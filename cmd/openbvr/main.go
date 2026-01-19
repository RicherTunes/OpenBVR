package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/RicherTunes/OpenBVR/internal/cache"
	"github.com/RicherTunes/OpenBVR/internal/config"
	"github.com/RicherTunes/OpenBVR/internal/ffmpeg"
	"github.com/RicherTunes/OpenBVR/internal/sniff"
	"github.com/RicherTunes/OpenBVR/internal/vlc"
)

const sniffMaxBytes = 1024 * 1024

var (
	version = "dev"
	commit  = ""
	date    = ""
)

func main() {
	// Flags (keep compatibility with older docs: use single-dash flags).
	vlcFlag := flag.String("vlc", "", "Path to vlc.exe (or VLC install folder)")
	ffmpegFlag := flag.String("ffmpeg", "", "Path to ffmpeg.exe (or folder)")
	ffprobeFlag := flag.String("ffprobe", "", "Path to ffprobe.exe (or folder)")
	configFlag := flag.String("config", "", "Path to openbvr.ini (default: per-user OpenBVR config)")

	noProbe := flag.Bool("no-probe", false, "Skip the cvlc probe step")
	probeSeconds := flag.Int("probe-seconds", 2, "Probe duration per demux candidate (seconds)")
	preferH265 := flag.Bool("prefer-h265", false, "If ambiguous, try HEVC demuxers first")

	noRemux := flag.Bool("no-remux", false, "Disable FFmpeg salvage")
	noTranscode := flag.Bool("no-transcode", false, "Never re-encode; only fast remux/copy attempts")
	forceRemux := flag.Bool("force-remux", false, "Always convert first (improves seeking on some raw files)")
	convertOnly := flag.Bool("convert-only", false, "Convert only; print output path and exit")

	exportSidecar := flag.Bool("export-sidecar", false, "Write output next to the .bvr (clip.openbvr.mp4/mkv)")
	outputFormat := flag.String("output-format", "auto", "auto|mp4|mkv")
	remuxDir := flag.String("remux-dir", "", "Cache folder (default: per-user OpenBVR cache)")
	cacheKeepDays := flag.Int("cache-keep-days", 30, "Cache retention days (0 disables cleanup)")
	assumeFPS := flag.Float64("assume-fps", 0, "Assumed FPS for raw streams (0 = use config/default 30)")

	debug := flag.Bool("debug", false, "Verbose logs")
	dryRun := flag.Bool("dry-run", false, "Do not launch VLC; only print what would happen")
	selfTest := flag.Bool("self-test", false, "Print tool discovery results and exit")
	printVersion := flag.Bool("version", false, "Print version and exit")

	flag.Usage = func() {
		exe := filepath.Base(os.Args[0])
		fmt.Fprintf(os.Stderr, "Usage:\n  %s [options] <file1.bvr> [file2.bvr ...]\n\n", exe)
		fmt.Fprintln(os.Stderr, "Notes:")
		fmt.Fprintln(os.Stderr, "  - This is a Windows-first tool (VLC/FFmpeg discovery is Windows-optimized).")
		fmt.Fprintln(os.Stderr, "  - On other OSes, you can still use -dry-run for testing.")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Examples:")
		fmt.Fprintf(os.Stderr, "  %s -debug \"clip.bvr\"\n", exe)
		fmt.Fprintf(os.Stderr, "  %s -prefer-h265 \"clip.bvr\"\n", exe)
		fmt.Fprintf(os.Stderr, "  %s -force-remux \"clip.bvr\"\n", exe)
		fmt.Fprintf(os.Stderr, "  %s -convert-only -export-sidecar -output-format mp4 \"clip.bvr\"\n", exe)
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Environment variables (override config):")
		fmt.Fprintln(os.Stderr, "  OPENBVR_VLC, OPENBVR_FFMPEG, OPENBVR_FFPROBE, OPENBVR_CACHE")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintf(os.Stderr, "Config file (default):\n  %s\n", config.DefaultPath())
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Options:")
		flag.PrintDefaults()
	}

	flag.Parse()
	paths := flag.Args()

	if *printVersion {
		v := version
		if commit != "" {
			v += " (" + commit + ")"
		}
		if date != "" {
			v += " " + date
		}
		fmt.Println(v)
		return
	}

	// Load config
	cfgPath := *configFlag
	if cfgPath == "" {
		cfgPath = config.DefaultPath()
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		logf(*debug, "[warn] failed to read config %s: %v\n", cfgPath, err)
	}

	// Resolve settings
	vlcValue := firstNonEmpty(*vlcFlag, os.Getenv("OPENBVR_VLC"), cfg.VLC)
	ffmpegValue := firstNonEmpty(*ffmpegFlag, os.Getenv("OPENBVR_FFMPEG"), cfg.FFmpeg)
	ffprobeValue := firstNonEmpty(*ffprobeFlag, os.Getenv("OPENBVR_FFPROBE"), cfg.FFprobe)

	cacheDir := firstNonEmpty(*remuxDir, os.Getenv("OPENBVR_CACHE"), cfg.CacheDir)
	if cacheDir == "" {
		cacheDir = cache.DefaultDir()
	}
	fps := cfg.AssumeFPS
	if fps <= 0 {
		fps = 30
	}
	if *assumeFPS > 0 {
		fps = *assumeFPS
	}

	// Discover VLC
	vlcPaths, vlcErr := vlc.Find(vlc.Options{VLCValue: vlcValue})
	if vlcErr != nil {
		fmt.Fprintf(os.Stderr, "Error: VLC not found. Install VLC or pass -vlc \"C:\\Program Files\\VideoLAN\\VLC\\vlc.exe\"\n")
		os.Exit(1)
	}

	// Discover FFmpeg (optional)
	ffPaths, ffErr := ffmpeg.Find(ffmpeg.Options{FFmpegValue: ffmpegValue, FFprobeValue: ffprobeValue})
	if ffErr != nil {
		logf(*debug, "[info] ffmpeg not found (salvage disabled unless you install it or run Setup.cmd): %v\n", ffErr)
	}

	if *selfTest {
		fmt.Println("OpenBVR self-test")
		fmt.Println("----------------")
		fmt.Printf("Config:  %s\n", cfgPath)
		fmt.Printf("VLC:     %s\n", vlcPaths.VLCPath)
		fmt.Printf("cVLC:    %s\n", vlcPaths.CVLCPath)
		if ffErr == nil {
			fmt.Printf("FFmpeg:  %s\n", ffPaths.FFmpegPath)
			fmt.Printf("FFprobe: %s\n", ffPaths.FFprobePath)
		} else {
			fmt.Println("FFmpeg:  (not found)")
		}
		fmt.Printf("Cache:   %s\n", cacheDir)
		fmt.Printf("FPS:     %g\n", fps)
		return
	}

	if len(paths) == 0 {
		flag.Usage()
		os.Exit(2)
	}

	// Ensure cache dir exists (if we might use it)
	if !*exportSidecar {
		_ = os.MkdirAll(cacheDir, 0o755)
		_ = cache.Cleanup(cacheDir, *cacheKeepDays)
	}

	// Process each path
	exitCode := 0
	for _, p := range paths {
		if err := handleOne(p, handleOptions{
			Debug:         *debug,
			DryRun:        *dryRun,
			PreferH265:    *preferH265,
			NoProbe:       *noProbe,
			ProbeSeconds:  *probeSeconds,
			NoRemux:       *noRemux,
			NoTranscode:   *noTranscode,
			ForceRemux:    *forceRemux,
			ConvertOnly:   *convertOnly,
			ExportSidecar: *exportSidecar,
			OutputFormat:  *outputFormat,
			CacheDir:      cacheDir,
			AssumeFPS:     fps,
			VLC:           vlcPaths,
			FF:            ffPaths,
			FFAvailable:   (ffErr == nil),
		}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			exitCode = 1
		}
	}

	os.Exit(exitCode)
}

type handleOptions struct {
	Debug         bool
	DryRun        bool
	PreferH265    bool
	NoProbe       bool
	ProbeSeconds  int
	NoRemux       bool
	NoTranscode   bool
	ForceRemux    bool
	ConvertOnly   bool
	ExportSidecar bool
	OutputFormat  string
	CacheDir      string
	AssumeFPS     float64
	VLC           vlc.FindResult
	FF            ffmpeg.FindResult
	FFAvailable   bool
}

func handleOne(path string, opt handleOptions) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	st, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("%s: %w", abs, err)
	}
	if st.IsDir() {
		return fmt.Errorf("%s: is a directory", abs)
	}

	prefix, err := readPrefix(abs, sniffMaxBytes)
	if err != nil {
		return fmt.Errorf("%s: read: %w", abs, err)
	}

	cont := sniff.DetectContainer(prefix)
	raw := sniff.DetectAnnexBCodec(prefix)
	logf(opt.Debug, "[debug] File: %s (%d bytes)\n", abs, st.Size())
	logf(opt.Debug, "[debug] Container: %s (%s)\n", cont.Kind, cont.Details)
	logf(opt.Debug, "[debug] Raw codec: %s (%s)\n", raw.Codec, raw.Details)

	candidates := vlc.DemuxCandidates(string(cont.Kind), string(raw.Codec), opt.PreferH265)
	logf(opt.Debug, "[debug] Demux candidates: %s\n", strings.Join(prettyCandidates(candidates), ", "))

	chosenDemux := "" // auto
	probeConfident := false

	if !opt.NoProbe && opt.VLC.CVLCPath != "" {
		bestScore := -1
		bestDemux := ""
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(opt.ProbeSeconds+3)*time.Second)
		defer cancel()
		for _, d := range candidates {
			name := d
			if name == "" {
				name = "auto"
			}
			logf(opt.Debug, "[debug] Probing demux=%s\n", name)
			r, err := vlc.Probe(ctx, opt.VLC.CVLCPath, abs, d, opt.ProbeSeconds)
			if err != nil {
				logf(opt.Debug, "[debug]   probe error: %v\n", err)
			}
			logf(opt.Debug, "[debug]   -> success=%v score=%d exit=%d dur=%s\n", r.Success, r.Score, r.ExitCode, r.Duration)
			if r.Score > bestScore {
				bestScore = r.Score
				bestDemux = d
			}
			if r.Success {
				chosenDemux = d
				probeConfident = true
				break
			}
		}
		if !probeConfident {
			chosenDemux = bestDemux // may be auto
		}
	} else {
		chosenDemux = candidates[0]
	}

	// Decide whether to salvage with FFmpeg.
	needRemux := false
	if opt.ConvertOnly || opt.ForceRemux || opt.ExportSidecar {
		needRemux = true
	}
	// If probe couldn't confidently open: prefer salvage if available.
	if !needRemux && !opt.NoProbe && opt.VLC.CVLCPath != "" && !probeConfident {
		needRemux = true
	}

	if opt.NoRemux {
		needRemux = false
	}

	if needRemux {
		if !opt.FFAvailable {
			return fmt.Errorf("%s: ffmpeg not found; cannot salvage. Install FFmpeg or run Setup.cmd.", abs)
		}
		out, err := convert(abs, st, cont, raw, opt)
		if err != nil {
			return fmt.Errorf("%s: ffmpeg salvage failed: %w", abs, err)
		}
		if opt.ConvertOnly {
			fmt.Println(out)
			return nil
		}
		if opt.DryRun {
			logf(true, "[dry-run] would launch VLC: %s\n", out)
			return nil
		}
		if err := vlc.Launch(opt.VLC.VLCPath, out, "", nil); err != nil {
			return fmt.Errorf("%s: launch VLC: %w", abs, err)
		}
		return nil
	}

	// Direct play.
	if opt.DryRun {
		d := chosenDemux
		if d == "" {
			d = "auto"
		}
		logf(true, "[dry-run] would launch VLC demux=%s: %s\n", d, abs)
		return nil
	}
	if err := vlc.Launch(opt.VLC.VLCPath, abs, chosenDemux, nil); err != nil {
		return fmt.Errorf("%s: launch VLC: %w", abs, err)
	}

	return nil
}

func convert(input string, st os.FileInfo, cont sniff.ContainerResult, raw sniff.RawResult, opt handleOptions) (string, error) {
	order := []string{"mp4", "mkv"}
	switch strings.ToLower(strings.TrimSpace(opt.OutputFormat)) {
	case "mp4":
		order = []string{"mp4", "mkv"}
	case "mkv":
		order = []string{"mkv", "mp4"}
	case "auto", "":
		order = []string{"mp4", "mkv"}
	default:
		return "", fmt.Errorf("invalid -output-format: %s", opt.OutputFormat)
	}

	// Output paths
	var outMP4, outMKV string
	if opt.ExportSidecar {
		dir := filepath.Dir(input)
		base := strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))
		outMP4 = filepath.Join(dir, base+".openbvr.mp4")
		outMKV = filepath.Join(dir, base+".openbvr.mkv")
	} else {
		key := cache.Key(input, st)
		outMP4 = cache.CachedPath(opt.CacheDir, key, ".mp4")
		outMKV = cache.CachedPath(opt.CacheDir, key, ".mkv")
	}

	// If cache already exists and looks sane, reuse.
	if !opt.ExportSidecar {
		if p := pickExisting(order, outMP4, outMKV); p != "" {
			if ok := seemsReusable(p, st.ModTime()); ok {
				logf(opt.Debug, "[debug] using cached conversion: %s\n", p)
				return p, nil
			}
		}
	}

	opts := ffmpeg.ConvertOptions{
		InputPath:   input,
		PreferOrder: order,
		OutputMP4:   outMP4,
		OutputMKV:   outMKV,
		RawCodec:    string(raw.Codec),
		AssumeFPS:   opt.AssumeFPS,
		NoTranscode: opt.NoTranscode,
		Timeout:     3 * time.Minute,
		Debug:       opt.Debug,
	}

	outPath, attempts, err := ffmpeg.ConvertBestEffort(opt.FF.FFmpegPath, opts)
	if opt.Debug {
		for _, a := range attempts {
			logf(true, "[debug] ffmpeg attempt %s success=%v exit=%d dur=%s\n", a.Name, a.Success, a.ExitCode, a.Duration)
			if !a.Success {
				logf(true, "[debug]   args: %s\n", strings.Join(a.Args, " "))
				logf(true, "[debug]   log: %s\n", truncate(a.Log, 500))
			}
		}
	}
	if err != nil {
		return "", err
	}
	return outPath, nil
}

func pickExisting(order []string, mp4 string, mkv string) string {
	for _, f := range order {
		switch f {
		case "mp4":
			if mp4 != "" {
				if st, err := os.Stat(mp4); err == nil && st.Size() > 0 {
					return mp4
				}
			}
		case "mkv":
			if mkv != "" {
				if st, err := os.Stat(mkv); err == nil && st.Size() > 0 {
					return mkv
				}
			}
		}
	}
	return ""
}

func seemsReusable(path string, inputMTime time.Time) bool {
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	// If output is newer than the input, assume it's good enough.
	return st.ModTime().After(inputMTime)
}

func readPrefix(path string, maxBytes int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	buf := make([]byte, maxBytes)
	n, err := io.ReadFull(f, buf)
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return buf[:n], nil
		}
		return nil, err
	}
	return buf[:n], nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func prettyCandidates(c []string) []string {
	out := make([]string, 0, len(c))
	for _, v := range c {
		if v == "" {
			out = append(out, "auto")
		} else {
			out = append(out, v)
		}
	}
	return out
}

func logf(enabled bool, format string, args ...any) {
	if enabled {
		fmt.Printf(format, args...)
	}
}

func truncate(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

// NOTE: This tool is primarily targeted at Windows.
// On non-Windows OSes it can still run in -dry-run mode for testing.
func init() {
	if runtime.GOOS != "windows" {
		// Allow running for tests/demo, but make it obvious.
		_ = context.Background()
	}
}
