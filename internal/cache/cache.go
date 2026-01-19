package cache

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// DefaultDir returns the default cache directory for OpenBVR.
func DefaultDir() string {
	// Prefer LocalAppData on Windows for consistency with the installer.
	if runtime.GOOS == "windows" {
		if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
			return filepath.Join(lad, "OpenBVR", "cache")
		}
	}
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "OpenBVR")
	}
	return "./cache"
}

// Key returns a stable-ish cache key for a given file based on path + size + mtime.
func Key(path string, st os.FileInfo) string {
	h := sha1.New()
	io.WriteString(h, path)
	io.WriteString(h, "\n")
	io.WriteString(h, fmt.Sprintf("%d", st.Size()))
	io.WriteString(h, "\n")
	io.WriteString(h, fmt.Sprintf("%d", st.ModTime().UnixNano()))
	return hex.EncodeToString(h.Sum(nil))
}

// CachedPath returns a cache output file path like openbvr_<key><ext>.
func CachedPath(cacheDir string, key string, ext string) string {
	return filepath.Join(cacheDir, fmt.Sprintf("openbvr_%s%s", key, ext))
}

// Cleanup removes files older than keepDays from cacheDir.
// keepDays <= 0 disables cleanup.
func Cleanup(cacheDir string, keepDays int) error {
	if keepDays <= 0 {
		return nil
	}
	cutoff := time.Now().Add(-time.Duration(keepDays) * 24 * time.Hour)
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(cacheDir, e.Name()))
		}
	}
	return nil
}
