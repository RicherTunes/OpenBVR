//go:build windows
// +build windows

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type Options struct {
	// VLC
	VlcPath      string
	NoProbe      bool
	ProbeSeconds int
	PreferH265   bool

	// FFmpeg salvage
	FfmpegPath     string
	FfprobePath    string
	NoRemux        bool
	NoTranscode    bool
	ForceRemux     bool
	ConvertOnly    bool
	RemuxDir       string
	CacheKeepDays  int
	RemuxTimeoutS  int

	// UX
	Debug      bool
	NoGuiError bool
}

type VlcPaths struct {
	VlcExe  string
	CvlcExe string
}

type FfmpegPaths struct {
	FfmpegExe  string
	FfprobeExe string
}

type ContainerDetect struct {
	Kind   string
	Offset int
}

type RawDetect struct {
	Codec          string
	FirstNalOffset int
}

type ProbeResult struct {
	Success       bool
	Score         int
	Elapsed       time.Duration
	ExitCode      int
	Demux         string // empty means auto
	Log           string
	WasTimeout    bool
	FatalDetected bool
}

type CmdResult struct {
	ExitCode   int
	Elapsed    time.Duration
	WasTimeout bool
	Output     string
}

func debugLog(opt Options, format string, a ...any) {
	if opt.Debug {
		fmt.Fprintf(os.Stderr, "[debug] "+format+"\n", a...)
	}
}

func warnLog(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "Warning: "+format+"\n", a...)
}

func errLog(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "Error: "+format+"\n", a...)
}

func messageBoxError(opt Options, title, text string) {
	if opt.NoGuiError {
		return
	}
	if runtime.GOOS != "windows" {
		return
	}
	user32 := syscall.NewLazyDLL("user32.dll")
	proc := user32.NewProc("MessageBoxW")
	lpText, _ := syscall.UTF16PtrFromString(text)
	lpCaption, _ := syscall.UTF16PtrFromString(title)
	// MB_OK | MB_ICONERROR
	proc.Call(0, uintptr(unsafe.Pointer(lpText)), uintptr(unsafe.Pointer(lpCaption)), 0x00000000|0x00000010)
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func which(exeName string) string {
	p, err := exec.LookPath(exeName)
	if err != nil {
		return ""
	}
	return p
}

func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

func normalizeExeOrDir(p string, exeName string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if dirExists(p) {
		return filepath.Join(p, exeName)
	}
	return p
}

func loadConfig() map[string]string {
	// Simple INI-ish: key=value per line. Comments: # or ;
	// Search order (first found wins):
	//  1) openbvr.ini next to executable
	//  2) %LOCALAPPDATA%\OpenBVR\openbvr.ini
	paths := []string{}
	if d := exeDir(); d != "" {
		paths = append(paths, filepath.Join(d, "openbvr.ini"))
	}
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		paths = append(paths, filepath.Join(la, "OpenBVR", "openbvr.ini"))
	}

	cfgPath := ""
	for _, p := range paths {
		if fileExists(p) {
			cfgPath = p
			break
		}
	}
	if cfgPath == "" {
		return map[string]string{}
	}

	f, err := os.Open(cfgPath)
	if err != nil {
		return map[string]string{}
	}
	defer f.Close()

	cfg := map[string]string{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		idx := strings.Index(line, "=")
		if idx <= 0 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(line[:idx]))
		v := strings.TrimSpace(line[idx+1:])
		if k != "" && v != "" {
			cfg[k] = v
		}
	}
	return cfg
}

func resolveVlcPaths(opt Options) (VlcPaths, error) {
	// Strategy:
	// 1) Explicit -vlc
	// 2) ENV OPENBVR_VLC
	// 3) PATH lookup
	// 4) Common install locations
	// 5) Registry query via reg.exe (Windows only)
	// 6) Local deps next to openbvr.exe (portable installs)

	candidates := []string{}

	if opt.VlcPath != "" {
		candidates = append(candidates, opt.VlcPath)
	}
	if env := os.Getenv("OPENBVR_VLC"); env != "" {
		candidates = append(candidates, env)
	}

	// Local portable deps: <exeDir>\deps\vlc\...\vlc.exe, and <exeDir>\vlc.exe
	if d := exeDir(); d != "" {
		candidates = append(candidates,
			filepath.Join(d, "vlc.exe"),
			filepath.Join(d, "deps", "vlc", "vlc.exe"),
			filepath.Join(d, "deps", "vlc", "VLC", "vlc.exe"),
		)
		// Try one level deep: deps\vlc\*\vlc.exe
		if entries, err := os.ReadDir(filepath.Join(d, "deps", "vlc")); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					candidates = append(candidates, filepath.Join(d, "deps", "vlc", e.Name(), "vlc.exe"))
				}
			}
		}
	}

	// PATH
	if p := which("vlc.exe"); p != "" {
		candidates = append(candidates, p)
	}

	// Common locations
	pf := os.Getenv("ProgramFiles")
	pfx86 := os.Getenv("ProgramFiles(x86)")
	if pf != "" {
		candidates = append(candidates, filepath.Join(pf, "VideoLAN", "VLC", "vlc.exe"))
	}
	if pfx86 != "" {
		candidates = append(candidates, filepath.Join(pfx86, "VideoLAN", "VLC", "vlc.exe"))
	}

	// Registry queries (Windows)
	if runtime.GOOS == "windows" {
		for _, p := range queryVlcFromRegistry() {
			candidates = append(candidates, p)
		}
	}

	vlcExe := ""
	for _, c := range candidates {
		c = normalizeExeOrDir(c, "vlc.exe")
		if c != "" && fileExists(c) {
			vlcExe = c
			break
		}
	}
	if vlcExe == "" {
		return VlcPaths{}, errors.New("could not find vlc.exe; install VLC, or run Setup.cmd, or pass -vlc with a path to vlc.exe")
	}

	vlcDir := filepath.Dir(vlcExe)
	cvlcExe := filepath.Join(vlcDir, "cvlc.exe")
	if !fileExists(cvlcExe) {
		// Fallback: PATH
		if p := which("cvlc.exe"); p != "" {
			cvlcExe = p
		} else {
			cvlcExe = "" // probe unavailable
		}
	}

	return VlcPaths{VlcExe: vlcExe, CvlcExe: cvlcExe}, nil
}

func queryVlcFromRegistry() []string {
	keys := []struct {
		hive string
		key  string
		val  string
	}{
		{"HKLM", "SOFTWARE\\VideoLAN\\VLC", "InstallDir"},
		{"HKLM", "SOFTWARE\\WOW6432Node\\VideoLAN\\VLC", "InstallDir"},
	}

	var out []string
	for _, k := range keys {
		cmd := exec.Command("reg", "query", fmt.Sprintf("%s\\%s", k.hive, k.key), "/v", k.val)
		b, err := cmd.CombinedOutput()
		if err != nil {
			continue
		}
		s := string(b)
		scanner := bufio.NewScanner(strings.NewReader(s))
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if strings.HasPrefix(strings.ToLower(line), strings.ToLower(k.val)) {
				fields := strings.Fields(line)
				if len(fields) >= 3 {
					val := strings.Join(fields[2:], " ")
					val = strings.TrimSpace(val)
					if val != "" {
						out = append(out, filepath.Join(val, "vlc.exe"))
					}
				}
			}
		}
	}
	return out
}

func resolveFfmpegPaths(opt Options) (FfmpegPaths, error) {
	// Strategy:
	// 1) Explicit -ffmpeg/-ffprobe
	// 2) ENV OPENBVR_FFMPEG / OPENBVR_FFPROBE
	// 3) Local deps next to openbvr.exe (portable installs)
	// 4) PATH lookup

	ffmpegCandidates := []string{}
	ffprobeCandidates := []string{}

	if opt.FfmpegPath != "" {
		ffmpegCandidates = append(ffmpegCandidates, opt.FfmpegPath)
	}
	if env := os.Getenv("OPENBVR_FFMPEG"); env != "" {
		ffmpegCandidates = append(ffmpegCandidates, env)
	}
	if opt.FfprobePath != "" {
		ffprobeCandidates = append(ffprobeCandidates, opt.FfprobePath)
	}
	if env := os.Getenv("OPENBVR_FFPROBE"); env != "" {
		ffprobeCandidates = append(ffprobeCandidates, env)
	}

	if d := exeDir(); d != "" {
		ffmpegCandidates = append(ffmpegCandidates,
			filepath.Join(d, "ffmpeg.exe"),
			filepath.Join(d, "deps", "ffmpeg", "bin", "ffmpeg.exe"),
			filepath.Join(d, "deps", "ffmpeg", "ffmpeg.exe"),
		)
		ffprobeCandidates = append(ffprobeCandidates,
			filepath.Join(d, "ffprobe.exe"),
			filepath.Join(d, "deps", "ffmpeg", "bin", "ffprobe.exe"),
			filepath.Join(d, "deps", "ffmpeg", "ffprobe.exe"),
		)
		// Try one level deep: deps\ffmpeg\*\bin\ffmpeg.exe
		if entries, err := os.ReadDir(filepath.Join(d, "deps", "ffmpeg")); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					ffmpegCandidates = append(ffmpegCandidates, filepath.Join(d, "deps", "ffmpeg", e.Name(), "bin", "ffmpeg.exe"))
					ffprobeCandidates = append(ffprobeCandidates, filepath.Join(d, "deps", "ffmpeg", e.Name(), "bin", "ffprobe.exe"))
				}
			}
		}
	}

	if p := which("ffmpeg.exe"); p != "" {
		ffmpegCandidates = append(ffmpegCandidates, p)
	}
	if p := which("ffprobe.exe"); p != "" {
		ffprobeCandidates = append(ffprobeCandidates, p)
	}

	ffmpegExe := ""
	for _, c := range ffmpegCandidates {
		c = normalizeExeOrDir(c, "ffmpeg.exe")
		if c != "" && fileExists(c) {
			ffmpegExe = c
			break
		}
	}
	ffprobeExe := ""
	for _, c := range ffprobeCandidates {
		c = normalizeExeOrDir(c, "ffprobe.exe")
		if c != "" && fileExists(c) {
			ffprobeExe = c
			break
		}
	}

	if ffmpegExe == "" {
		return FfmpegPaths{}, errors.New("could not find ffmpeg.exe; install FFmpeg, run Setup.cmd, or pass -ffmpeg with a path to ffmpeg.exe")
	}

	return FfmpegPaths{FfmpegExe: ffmpegExe, FfprobeExe: ffprobeExe}, nil
}

func readFilePrefix(path string, maxBytes int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	buf := make([]byte, maxBytes)
	n, err := io.ReadFull(f, buf)
	if err != nil {
		if err == io.ErrUnexpectedEOF || err == io.EOF {
			return buf[:n], nil
		}
		return nil, err
	}
	return buf[:n], nil
}

func bytesASCII(b []byte, off, n int) string {
	if off < 0 || n <= 0 {
		return ""
	}
	if off+n > len(b) {
		return ""
	}
	return string(b[off : off+n])
}

func detectContainer(b []byte) ContainerDetect {
	if len(b) >= 12 {
		if bytesASCII(b, 4, 4) == "ftyp" {
			return ContainerDetect{Kind: "mp4", Offset: 0}
		}
	}
	if len(b) >= 4 {
		// MKV/WebM
		if b[0] == 0x1A && b[1] == 0x45 && b[2] == 0xDF && b[3] == 0xA3 {
			return ContainerDetect{Kind: "mkv", Offset: 0}
		}
		if bytesASCII(b, 0, 3) == "FLV" {
			return ContainerDetect{Kind: "flv", Offset: 0}
		}
		if b[0] == 0x00 && b[1] == 0x00 && b[2] == 0x01 && b[3] == 0xBA {
			return ContainerDetect{Kind: "mpegps", Offset: 0}
		}
		if bytesASCII(b, 0, 4) == "RIFF" && len(b) >= 12 {
			kind := bytesASCII(b, 8, 4)
			if kind == "AVI " || kind == "AVIX" {
				return ContainerDetect{Kind: "avi", Offset: 0}
			}
		}
	}
	// ASF/WMV GUID
	if len(b) >= 16 {
		asf := []byte{0x30, 0x26, 0xB2, 0x75, 0x8E, 0x66, 0xCF, 0x11, 0xA6, 0xD9, 0x00, 0xAA, 0x00, 0x62, 0xCE, 0x6C}
		if bytes.Equal(b[:16], asf) {
			return ContainerDetect{Kind: "asf", Offset: 0}
		}
	}
	// MPEG-TS sync byte 0x47 every 188 bytes; find alignment within first 188
	maxCheck := len(b)
	if maxCheck > 188*6 {
		maxCheck = 188 * 6
	}
	for start := 0; start < 188 && start+188*3 < maxCheck; start++ {
		if b[start] == 0x47 && b[start+188] == 0x47 && b[start+376] == 0x47 {
			return ContainerDetect{Kind: "ts", Offset: start}
		}
	}
	return ContainerDetect{Kind: "unknown", Offset: 0}
}

func detectAnnexBCodec(b []byte) RawDetect {
	firstNal := -1
	sawH264Sps := false
	sawHevcParamSet := false

	limit := len(b)
	for i := 0; i < limit-6; i++ {
		startLen := 0
		if b[i] == 0x00 && b[i+1] == 0x00 && b[i+2] == 0x01 {
			startLen = 3
		} else if b[i] == 0x00 && b[i+1] == 0x00 && b[i+2] == 0x00 && b[i+3] == 0x01 {
			startLen = 4
		}
		if startLen == 0 {
			continue
		}
		if firstNal < 0 {
			firstNal = i
		}
		if i+startLen >= len(b) {
			break
		}
		hdr := b[i+startLen]

		// H.264 NAL type
		h264Type := hdr & 0x1F
		if h264Type == 7 {
			sawH264Sps = true
			break
		}
		// HEVC NAL type
		hevcType := (hdr >> 1) & 0x3F
		if hevcType == 32 || hevcType == 33 || hevcType == 34 {
			sawHevcParamSet = true
			break
		}
	}
	if sawHevcParamSet {
		return RawDetect{Codec: "hevc", FirstNalOffset: firstNal}
	}
	if sawH264Sps {
		return RawDetect{Codec: "h264", FirstNalOffset: firstNal}
	}
	return RawDetect{Codec: "unknown", FirstNalOffset: firstNal}
}

func demuxCandidates(containerKind, rawCodec string, preferH265 bool) []string {
	// empty string means auto
	// Note: demux module names vary slightly across VLC versions. We try a handful.
	if containerKind != "unknown" && containerKind != "ts" {
		return []string{""}
	}
	if containerKind == "ts" {
		return []string{"", "mpegts", "ts"}
	}

	h264List := []string{"h264", "h26x"}
	h265List := []string{"hevc", "h265", "h26x"}
	tsList := []string{"mpegts", "ts"}

	addUnique := func(dst []string, items ...string) []string {
		set := map[string]bool{}
		for _, d := range dst {
			set[d] = true
		}
		for _, it := range items {
			if !set[it] {
				dst = append(dst, it)
				set[it] = true
			}
		}
		return dst
	}

	if rawCodec == "h264" {
		c := []string{}
		c = addUnique(c, "h264", "h26x", "")
		c = addUnique(c, tsList...)
		c = addUnique(c, "hevc", "h265")
		return c
	}
	if rawCodec == "hevc" {
		c := []string{}
		c = addUnique(c, "hevc", "h265", "h26x", "")
		c = addUnique(c, tsList...)
		c = addUnique(c, "h264")
		return c
	}

	c := []string{""}
	if preferH265 {
		c = addUnique(c, h265List...)
		c = addUnique(c, h264List...)
	} else {
		c = addUnique(c, h264List...)
		c = addUnique(c, h265List...)
	}
	c = addUnique(c, tsList...)
	return c
}

func probeVlc(opt Options, cvlcExe, file, demux string) ProbeResult {
	args := []string{
		"-I", "dummy",
		"--vout", "dummy",
		"--aout", "dummy",
		"--no-video-title-show",
		"--no-sub-autodetect-file",
		"--play-and-exit",
		"--run-time", fmt.Sprintf("%d", opt.ProbeSeconds),
		"-vv",
	}
	if demux != "" {
		args = append(args, "--demux="+demux)
	}
	args = append(args, file, "vlc://quit")

	timeout := time.Duration(opt.ProbeSeconds)*time.Second + 8*time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, cvlcExe, args...)
	start := time.Now()
	outBytes, err := cmd.CombinedOutput()
	elapsed := time.Since(start)

	wasTimeout := ctx.Err() == context.DeadlineExceeded

	exitCode := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}

	out := string(outBytes)
	outLower := strings.ToLower(out)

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
		score += 1
	}
	if exitCode == 0 {
		score += 1
	}
	if elapsed >= time.Duration(opt.ProbeSeconds)*time.Second-250*time.Millisecond {
		score += 2
	}
	if strings.Contains(outLower, "using demux module") {
		score += 1
	}
	if strings.Contains(outLower, "decoder") {
		score += 1
	}
	if strings.Contains(outLower, "eof") || strings.Contains(outLower, "end of") {
		score += 1
	}

	success := (!fatal) && (score >= 3)
	if wasTimeout {
		if !fatal {
			score += 1
		}
	}

	return ProbeResult{
		Success:       success,
		Score:         score,
		Elapsed:       elapsed,
		ExitCode:      exitCode,
		Demux:         demux,
		Log:           out,
		WasTimeout:    wasTimeout,
		FatalDetected: fatal,
	}
}

func launchVlc(vlcExe, file, demux string) error {
	args := []string{"--no-video-title-show", "--no-sub-autodetect-file"}
	if demux != "" {
		args = append(args, "--demux="+demux)
	}
	args = append(args, file)

	cmd := exec.Command(vlcExe, args...)
	return cmd.Start()
}

func defaultRemuxDir() string {
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		return filepath.Join(la, "OpenBVR", "cache")
	}
	if tmp := os.Getenv("TEMP"); tmp != "" {
		return filepath.Join(tmp, "OpenBVR", "cache")
	}
	return filepath.Join(os.TempDir(), "OpenBVR", "cache")
}

func cacheKey(path string, st os.FileInfo) string {
	// Include absolute path + size + modtime to avoid collisions and to refresh when file changes.
	abs := path
	if p, err := filepath.Abs(path); err == nil {
		abs = p
	}
	key := fmt.Sprintf("%s|%d|%d", abs, st.Size(), st.ModTime().UnixNano())
	sum := sha1.Sum([]byte(key))
	// short (8 bytes => 16 hex) is plenty
	return hex.EncodeToString(sum[:8])
}

func ensureDir(path string) error {
	return os.MkdirAll(path, 0o755)
}

func cleanupCache(opt Options, dir string) {
	if opt.CacheKeepDays <= 0 {
		return
	}
	cutoff := time.Now().Add(-time.Duration(opt.CacheKeepDays) * 24 * time.Hour)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "openbvr_") {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := e.Info()
		if err != nil {
			continue
		}
		// Remove old cache media + stale locks
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(path)
			continue
		}
		if strings.HasSuffix(strings.ToLower(name), ".lock") {
			// lock older than 2 hours is stale
			if info.ModTime().Before(time.Now().Add(-2 * time.Hour)) {
				_ = os.Remove(path)
			}
		}
	}
}

func acquireLock(opt Options, lockPath string, waitMax time.Duration) (release func(), ok bool, err error) {
	deadline := time.Now().Add(waitMax)
	for {
		f, e := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if e == nil {
			// Write a tiny stamp for humans
			_, _ = f.WriteString(fmt.Sprintf("pid=%d time=%s\n", os.Getpid(), time.Now().Format(time.RFC3339)))
			_ = f.Close()
			return func() { _ = os.Remove(lockPath) }, true, nil
		}
		if !errors.Is(e, os.ErrExist) {
			return nil, false, e
		}
		// lock exists
		if time.Now().After(deadline) {
			return nil, false, nil
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func runCommand(exe string, args []string, timeout time.Duration) CmdResult {
	ctx := context.Background()
	cancel := func() {}
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
	}
	defer cancel()

	cmd := exec.CommandContext(ctx, exe, args...)
	start := time.Now()
	outBytes, err := cmd.CombinedOutput()
	elapsed := time.Since(start)

	wasTimeout := ctx.Err() == context.DeadlineExceeded
	exitCode := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}
	return CmdResult{ExitCode: exitCode, Elapsed: elapsed, WasTimeout: wasTimeout, Output: string(outBytes)}
}

func safeRemove(path string) {
	_ = os.Remove(path)
}

func isProbablyValidMediaFile(path string) bool {
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	if st.IsDir() {
		return false
	}
	// Very small outputs are usually failures
	return st.Size() > 256*1024
}

func remuxWithFfmpeg(opt Options, ff FfmpegPaths, vlc VlcPaths, inPath string, st os.FileInfo, container ContainerDetect, raw RawDetect) (string, error) {
	remuxDir := opt.RemuxDir
	if remuxDir == "" {
		remuxDir = defaultRemuxDir()
	}
	if err := ensureDir(remuxDir); err != nil {
		return "", fmt.Errorf("cannot create remux dir '%s': %w", remuxDir, err)
	}

	cleanupCache(opt, remuxDir)

	key := cacheKey(inPath, st)
	outMp4 := filepath.Join(remuxDir, "openbvr_"+key+".mp4")
	outMkv := filepath.Join(remuxDir, "openbvr_"+key+".mkv")

	// If cache exists, reuse
	if isProbablyValidMediaFile(outMp4) {
		debugLog(opt, "Using cached: %s", outMp4)
		return outMp4, nil
	}
	if isProbablyValidMediaFile(outMkv) {
		debugLog(opt, "Using cached: %s", outMkv)
		return outMkv, nil
	}

	// Lock to avoid double remuxing the same file concurrently
	lockPath := outMp4 + ".lock"
	release, ok, err := acquireLock(opt, lockPath, 30*time.Second)
	if err != nil {
		return "", fmt.Errorf("cannot create lock: %w", err)
	}
	if ok {
		defer release()
	} else {
		// Couldn't lock; maybe another process is working. Wait a bit for output to appear.
		debugLog(opt, "Lock busy, waiting briefly for cache to appear...")
		time.Sleep(2 * time.Second)
		if isProbablyValidMediaFile(outMp4) {
			return outMp4, nil
		}
		if isProbablyValidMediaFile(outMkv) {
			return outMkv, nil
		}
		// Proceed without lock.
	}

	// Decide how to feed ffmpeg
	skipBytes := 0
	if raw.FirstNalOffset > 0 {
		skipBytes = raw.FirstNalOffset
	} else if container.Kind == "ts" && container.Offset > 0 {
		skipBytes = container.Offset
	}

	inputFormat := "" // let ffmpeg auto-detect
	if raw.Codec == "h264" {
		inputFormat = "h264"
	} else if raw.Codec == "hevc" {
		inputFormat = "hevc"
	}

	timeout := time.Duration(opt.RemuxTimeoutS) * time.Second
	if opt.RemuxTimeoutS <= 0 {
		timeout = 0
	}

	runAttempt := func(label string, outPath string, args []string) (string, error) {
		partial := outPath + ".partial"
		safeRemove(partial)

		fullArgs := []string{"-hide_banner", "-nostdin", "-y"}
		if opt.Debug {
			fullArgs = append(fullArgs, "-loglevel", "info")
		} else {
			fullArgs = append(fullArgs, "-loglevel", "error")
		}
		// Better odds on damaged clips
		fullArgs = append(fullArgs,
			"-fflags", "+genpts+discardcorrupt",
			"-err_detect", "ignore_err",
			"-probesize", "10M",
			"-analyzeduration", "10M",
		)
		fullArgs = append(fullArgs, args...)
		fullArgs = append(fullArgs, partial)

		debugLog(opt, "FFmpeg attempt (%s): %s %s", label, ff.FfmpegExe, strings.Join(fullArgs, " "))
		res := runCommand(ff.FfmpegExe, fullArgs, timeout)
		if opt.Debug {
			log := res.Output
			if len(log) > 4000 {
				log = log[len(log)-4000:]
			}
			debugLog(opt, "FFmpeg (%s) exit=%d elapsed=%s timeout=%v\n%s", label, res.ExitCode, res.Elapsed.Round(10*time.Millisecond), res.WasTimeout, log)
		}

		if res.ExitCode != 0 || res.WasTimeout {
			safeRemove(partial)
			return "", fmt.Errorf("ffmpeg %s failed (exit=%d timeout=%v)", label, res.ExitCode, res.WasTimeout)
		}
		if !isProbablyValidMediaFile(partial) {
			safeRemove(partial)
			return "", fmt.Errorf("ffmpeg %s produced an invalid output", label)
		}

		// Replace destination atomically-ish
		safeRemove(outPath)
		if err := os.Rename(partial, outPath); err != nil {
			// If rename fails (common on Windows across volumes), fall back to copy
			in, e1 := os.Open(partial)
			if e1 != nil {
				safeRemove(partial)
				return "", fmt.Errorf("rename failed and cannot open partial: %w", err)
			}
			defer in.Close()
			out, e2 := os.Create(outPath)
			if e2 != nil {
				safeRemove(partial)
				return "", fmt.Errorf("rename failed and cannot create output: %w", err)
			}
			_, e3 := io.Copy(out, in)
			_ = out.Close()
			safeRemove(partial)
			if e3 != nil {
				safeRemove(outPath)
				return "", fmt.Errorf("copy after rename failed: %w", e3)
			}
		}

		// Optional: probe the output with VLC headless for extra confidence
		if vlc.CvlcExe != "" && !opt.NoProbe {
			probe := probeVlc(opt, vlc.CvlcExe, outPath, "")
			debugLog(opt, "Probe converted output: success=%v score=%d", probe.Success, probe.Score)
			if !probe.Success {
				return "", fmt.Errorf("converted output still not VLC-playable")
			}
		}

		return outPath, nil
	}

	buildInputArgs := func() []string {
		args := []string{}
		if inputFormat != "" {
			args = append(args, "-f", inputFormat)
		}
		if skipBytes > 0 {
			args = append(args, "-skip_initial_bytes", strconv.Itoa(skipBytes))
		}
		args = append(args, "-i", inPath)
		return args
	}

	// Attempt 1: remux/copy to MP4 (video+audio only)
	{
		args := []string{}
		args = append(args, buildInputArgs()...)
		args = append(args,
			"-map", "0:v?",
			"-map", "0:a?",
			"-dn", "-sn",
			"-c", "copy",
			"-movflags", "+faststart",
		)
		out, err := runAttempt("copy->mp4", outMp4, args)
		if err == nil {
			return out, nil
		}
		debugLog(opt, "copy->mp4 failed: %v", err)
	}

	// Attempt 2: remux/copy to MKV (more forgiving)
	{
		args := []string{}
		args = append(args, buildInputArgs()...)
		args = append(args,
			"-map", "0:v?",
			"-map", "0:a?",
			"-dn", "-sn",
			"-c", "copy",
			"-f", "matroska",
		)
		out, err := runAttempt("copy->mkv", outMkv, args)
		if err == nil {
			return out, nil
		}
		debugLog(opt, "copy->mkv failed: %v", err)
	}

	if opt.NoTranscode {
		return "", fmt.Errorf("all copy-remux attempts failed (transcode disabled)")
	}

	// Attempt 3: transcode to H.264/AAC MP4 (slow but usually works)
	{
		args := []string{}
		args = append(args, buildInputArgs()...)
		args = append(args,
			"-map", "0:v?",
			"-map", "0:a?",
			"-dn", "-sn",
			"-c:v", "libx264",
			"-preset", "veryfast",
			"-crf", "23",
			"-pix_fmt", "yuv420p",
			"-c:a", "aac",
			"-b:a", "128k",
			"-movflags", "+faststart",
		)
		out, err := runAttempt("xcode(libx264)->mp4", outMp4, args)
		if err == nil {
			return out, nil
		}
		debugLog(opt, "xcode(libx264)->mp4 failed: %v", err)
	}

	// Attempt 4: transcode with MPEG-4 (fallback when libx264 isn't available)
	{
		args := []string{}
		args = append(args, buildInputArgs()...)
		args = append(args,
			"-map", "0:v?",
			"-map", "0:a?",
			"-dn", "-sn",
			"-c:v", "mpeg4",
			"-q:v", "5",
			"-c:a", "aac",
			"-b:a", "128k",
			"-movflags", "+faststart",
		)
		out, err := runAttempt("xcode(mpeg4)->mp4", outMp4, args)
		if err == nil {
			return out, nil
		}
		debugLog(opt, "xcode(mpeg4)->mp4 failed: %v", err)
	}

	return "", fmt.Errorf("all ffmpeg salvage attempts failed")
}

func usage() {
	fmt.Fprintf(os.Stderr, `OpenBVR - smart VLC launcher for Blue Iris .bvr files (with FFmpeg salvage)

Usage:
  openbvr.exe [options] <file1.bvr> [file2.bvr ...]

Options:
  -vlc <path>            Path to vlc.exe OR VLC install folder
  -no-probe              Skip headless VLC probe step (faster, less robust)
  -probe-seconds <n>     Probe duration per candidate (1..10). Default 2
  -prefer-h265           When ambiguous, try HEVC demux candidates before H.264

  -ffmpeg <path>         Path to ffmpeg.exe OR FFmpeg folder (used only when salvage needed)
  -ffprobe <path>        Path to ffprobe.exe OR folder (optional)
  -no-remux              Disable FFmpeg salvage fallback entirely
  -no-transcode          Never re-encode; only attempt fast remux/copy (MP4 then MKV)
  -force-remux           Always convert to cache first, then play the converted file
  -convert-only          Convert to cache only; print output path; do NOT launch VLC
  -remux-dir <path>      Cache/output folder (default: %LOCALAPPDATA%\OpenBVR\cache)
  -cache-keep-days <n>   Delete OpenBVR cache files older than N days (default 30, 0 disables)
  -remux-timeout <sec>   Timeout for each FFmpeg attempt (0 = no timeout). Default 0

  -debug                 Print debug details
  -no-gui-error          Never show Windows error popups

Env:
  OPENBVR_VLC
  OPENBVR_FFMPEG
  OPENBVR_FFPROBE

Config file (optional):
  openbvr.ini next to openbvr.exe OR %LOCALAPPDATA%\OpenBVR\openbvr.ini
  keys: vlc=..., ffmpeg=..., ffprobe=...

Notes:
  - OpenBVR first tries to open the .bvr directly in VLC (probing a few demuxers).
  - If that fails, it will try to salvage the file via FFmpeg into a cached MP4/MKV and play that.
`)
}

func main() {
	var opt Options
	flag.StringVar(&opt.VlcPath, "vlc", "", "Path to vlc.exe or VLC folder")
	flag.BoolVar(&opt.NoProbe, "no-probe", false, "Skip probe step")
	flag.IntVar(&opt.ProbeSeconds, "probe-seconds", 2, "Probe duration per candidate")
	flag.BoolVar(&opt.PreferH265, "prefer-h265", false, "Prefer HEVC candidates")

	flag.StringVar(&opt.FfmpegPath, "ffmpeg", "", "Path to ffmpeg.exe or FFmpeg folder")
	flag.StringVar(&opt.FfprobePath, "ffprobe", "", "Path to ffprobe.exe or folder")
	flag.BoolVar(&opt.NoRemux, "no-remux", false, "Disable FFmpeg salvage fallback")
	flag.BoolVar(&opt.NoTranscode, "no-transcode", false, "Disable re-encode fallback")
	flag.BoolVar(&opt.ForceRemux, "force-remux", false, "Always convert to cache first")
	flag.BoolVar(&opt.ConvertOnly, "convert-only", false, "Convert to cache only")
	flag.StringVar(&opt.RemuxDir, "remux-dir", "", "Cache/output folder")
	flag.IntVar(&opt.CacheKeepDays, "cache-keep-days", 30, "Days to keep cache files")
	flag.IntVar(&opt.RemuxTimeoutS, "remux-timeout", 0, "FFmpeg attempt timeout seconds")

	flag.BoolVar(&opt.Debug, "debug", false, "Debug output")
	flag.BoolVar(&opt.NoGuiError, "no-gui-error", false, "Disable Windows error popups")

	flag.Usage = usage
	flag.Parse()

	if opt.ProbeSeconds < 1 {
		opt.ProbeSeconds = 1
	}
	if opt.ProbeSeconds > 10 {
		opt.ProbeSeconds = 10
	}
	if opt.CacheKeepDays < 0 {
		opt.CacheKeepDays = 0
	}
	if opt.RemuxTimeoutS < 0 {
		opt.RemuxTimeoutS = 0
	}

	files := flag.Args()
	if len(files) == 0 {
		usage()
		messageBoxError(opt, "OpenBVR", "No file provided.\n\nUsage: openbvr.exe <file1.bvr> [file2.bvr ...]")
		os.Exit(2)
	}

	cfg := loadConfig()
	// Apply config values only if flags and env are not set.
	if opt.VlcPath == "" && os.Getenv("OPENBVR_VLC") == "" {
		if v, ok := cfg["vlc"]; ok {
			opt.VlcPath = v
		}
	}
	if opt.FfmpegPath == "" && os.Getenv("OPENBVR_FFMPEG") == "" {
		if v, ok := cfg["ffmpeg"]; ok {
			opt.FfmpegPath = v
		}
	}
	if opt.FfprobePath == "" && os.Getenv("OPENBVR_FFPROBE") == "" {
		if v, ok := cfg["ffprobe"]; ok {
			opt.FfprobePath = v
		}
	}

	vlc, err := resolveVlcPaths(opt)
	if err != nil {
		errLog("%v", err)
		messageBoxError(opt, "OpenBVR", err.Error())
		os.Exit(1)
	}

	debugLog(opt, "vlc.exe:  %s", vlc.VlcExe)
	debugLog(opt, "cvlc.exe: %s", vlc.CvlcExe)

	for _, f := range files {
		path := f
		if p, err := filepath.Abs(path); err == nil {
			path = p
		}

		st, err := os.Stat(path)
		if err != nil {
			warnLog("cannot stat '%s': %v", path, err)
			continue
		}
		if st.IsDir() {
			warnLog("'%s' is a directory; skipping", path)
			continue
		}

		debugLog(opt, "File: %s (%.2f MB)", path, float64(st.Size())/1024.0/1024.0)

		buf, err := readFilePrefix(path, 1024*1024)
		if err != nil {
			debugLog(opt, "Could not read prefix (continuing anyway): %v", err)
			buf = nil
		}

		container := ContainerDetect{Kind: "unknown", Offset: 0}
		raw := RawDetect{Codec: "unknown", FirstNalOffset: -1}
		if len(buf) > 0 {
			container = detectContainer(buf)
			raw = detectAnnexBCodec(buf)
		}

		debugLog(opt, "Container: %s", container.Kind)
		debugLog(opt, "Raw codec: %s", raw.Codec)

		// Optional: force-remux path
		if opt.ForceRemux || opt.ConvertOnly {
			if opt.NoRemux {
				errLog("-force-remux/-convert-only requested but -no-remux is set")
				messageBoxError(opt, "OpenBVR", "Force-remux/convert-only requested, but -no-remux is enabled.")
				continue
			}
			ff, ferr := resolveFfmpegPaths(opt)
			if ferr != nil {
				errLog("%v", ferr)
				messageBoxError(opt, "OpenBVR", ferr.Error())
				continue
			}
			out, ferr := remuxWithFfmpeg(opt, ff, vlc, path, st, container, raw)
			if ferr != nil {
				errLog("FFmpeg salvage failed: %v", ferr)
				messageBoxError(opt, "OpenBVR", "FFmpeg salvage failed.\n\n"+ferr.Error())
				continue
			}
			if opt.ConvertOnly {
				fmt.Println(out)
				continue
			}
			if err := launchVlc(vlc.VlcExe, out, ""); err != nil {
				errLog("launching VLC: %v", err)
				messageBoxError(opt, "OpenBVR", "Failed to launch VLC.\n\n"+err.Error())
			}
			continue
		}

		// Phase 1: try direct VLC open (probe demux candidates)
		chosen := "" // auto
		if !opt.NoProbe && vlc.CvlcExe != "" {
			cands := demuxCandidates(container.Kind, raw.Codec, opt.PreferH265)
			if opt.Debug {
				names := []string{}
				for _, c := range cands {
					if c == "" {
						names = append(names, "auto")
					} else {
						names = append(names, c)
					}
				}
				debugLog(opt, "Candidates: %s", strings.Join(names, ", "))
			}

			var best ProbeResult
			haveBest := false
			for _, d := range cands {
				name := d
				if name == "" {
					name = "auto"
				}
				debugLog(opt, "Probing demux=%s ...", name)
				r := probeVlc(opt, vlc.CvlcExe, path, d)
				debugLog(opt, "  -> success=%v score=%d exit=%d elapsed=%s timeout=%v fatal=%v", r.Success, r.Score, r.ExitCode, r.Elapsed.Round(10*time.Millisecond), r.WasTimeout, r.FatalDetected)

				if !haveBest || r.Score > best.Score {
					best = r
					haveBest = true
				}
				if r.Success {
					best = r
					haveBest = true
					break
				}
			}

			if haveBest && best.Score >= 3 {
				chosen = best.Demux
				chosenName := chosen
				if chosenName == "" {
					chosenName = "auto"
				}
				debugLog(opt, "Chosen demux: %s", chosenName)
				if err := launchVlc(vlc.VlcExe, path, chosen); err != nil {
					errLog("launching VLC: %v", err)
					messageBoxError(opt, "OpenBVR", "Failed to launch VLC.\n\n"+err.Error())
				}
				continue
			}

			warnLog("VLC probe couldn't confidently open '%s'.", path)
			if opt.Debug && haveBest {
				log := best.Log
				if len(log) > 1500 {
					log = log[:1500]
				}
				debugLog(opt, "Best probe log (truncated):\n%s", log)
			}
		} else {
			debugLog(opt, "Probe disabled or cvlc.exe not found; skipping direct probe")
		}

		// Phase 2: salvage via FFmpeg (unless disabled)
		if opt.NoRemux {
			warnLog("Remux disabled (-no-remux). Launching VLC with auto anyway.")
			if err := launchVlc(vlc.VlcExe, path, ""); err != nil {
				errLog("launching VLC: %v", err)
				messageBoxError(opt, "OpenBVR", "Failed to launch VLC.\n\n"+err.Error())
			}
			continue
		}

		ff, ferr := resolveFfmpegPaths(opt)
		if ferr != nil {
			warnLog("%v", ferr)
			warnLog("Launching VLC with auto anyway (may fail).")
			if err := launchVlc(vlc.VlcExe, path, ""); err != nil {
				errLog("launching VLC: %v", err)
				messageBoxError(opt, "OpenBVR", "Failed to launch VLC.\n\n"+err.Error())
			}
			continue
		}

		debugLog(opt, "ffmpeg.exe:  %s", ff.FfmpegExe)
		debugLog(opt, "ffprobe.exe: %s", ff.FfprobeExe)

		out, ferr := remuxWithFfmpeg(opt, ff, vlc, path, st, container, raw)
		if ferr != nil {
			errLog("FFmpeg salvage failed: %v", ferr)
			messageBoxError(opt, "OpenBVR", "FFmpeg salvage failed.\n\n"+ferr.Error())
			warnLog("Launching VLC with auto anyway (may fail).")
			_ = launchVlc(vlc.VlcExe, path, "")
			continue
		}

		if opt.ConvertOnly {
			fmt.Println(out)
			continue
		}
		if err := launchVlc(vlc.VlcExe, out, ""); err != nil {
			errLog("launching VLC on converted output: %v", err)
			messageBoxError(opt, "OpenBVR", "Failed to launch VLC.\n\n"+err.Error())
		}
	}
}
