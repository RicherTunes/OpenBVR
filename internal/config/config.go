package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Config represents OpenBVR configuration.
//
// File format: a tiny INI-ish file:
//
//	; comment
//	key=value
//
// Supported keys (case-insensitive):
//
//	vlc, ffmpeg, ffprobe, cache, assume_fps
//
// Values may be absolute paths or directories. If a value is a directory, the
// corresponding executable name will be appended (e.g. vlc.exe, ffmpeg.exe).
type Config struct {
	VLC       string
	FFmpeg    string
	FFprobe   string
	CacheDir  string
	AssumeFPS float64
}

// DefaultPath returns the default config path for the current OS.
func DefaultPath() string {
	if runtime.GOOS == "windows" {
		if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
			return filepath.Join(lad, "OpenBVR", "openbvr.ini")
		}
	}
	// Cross-platform fallback
	if ud := os.Getenv("XDG_CONFIG_HOME"); ud != "" {
		return filepath.Join(ud, "OpenBVR", "openbvr.ini")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".config", "OpenBVR", "openbvr.ini")
	}
	return "openbvr.ini"
}

// Load reads configuration from path. If the file does not exist, returns a zero-value config and nil error.
func Load(path string) (Config, error) {
	var cfg Config
	if path == "" {
		return cfg, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("open config: %w", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		idx := strings.Index(line, "=")
		if idx < 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:idx]))
		val := strings.TrimSpace(line[idx+1:])
		if val == "" {
			continue
		}
		// Allow environment variable expansion like %LOCALAPPDATA% on Windows or $HOME.
		val = expandEnv(val)
		switch key {
		case "vlc":
			cfg.VLC = val
		case "ffmpeg":
			cfg.FFmpeg = val
		case "ffprobe":
			cfg.FFprobe = val
		case "cache":
			cfg.CacheDir = val
		case "assume_fps":
			if f, err := strconv.ParseFloat(val, 64); err == nil {
				cfg.AssumeFPS = f
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return cfg, fmt.Errorf("read config: %w", err)
	}
	return cfg, nil
}

// ResolveExe returns an executable path based on a possibly-directory value.
// If value is empty, returns empty.
func ResolveExe(value, exeName string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	v := value
	// If it ends with a path separator, treat as directory.
	if strings.HasSuffix(v, string(os.PathSeparator)) {
		return filepath.Join(strings.TrimRight(v, string(os.PathSeparator)), exeName)
	}
	// If it is an existing directory, treat as directory.
	if st, err := os.Stat(v); err == nil && st.IsDir() {
		return filepath.Join(v, exeName)
	}
	return v
}

func expandEnv(s string) string {
	// Support Windows %VAR% style and Unix $VAR style.
	// os.ExpandEnv only supports $VAR, so we do a simple %VAR% pass.
	out := s
	if runtime.GOOS == "windows" {
		// Replace %VAR% patterns.
		for {
			start := strings.Index(out, "%")
			if start < 0 {
				break
			}
			end := strings.Index(out[start+1:], "%")
			if end < 0 {
				break
			}
			end = start + 1 + end
			name := out[start+1 : end]
			val := os.Getenv(name)
			out = out[:start] + val + out[end+1:]
		}
	}
	out = os.ExpandEnv(out)
	return out
}
