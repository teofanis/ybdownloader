package downloader

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Files are downloaded as "Title [videoID].ext" so that different videos sharing
// a title never touch each other's files, not even partial ones. Once complete,
// the ID is dropped unless "Title.ext" is already taken.

// finalNameMu makes checking for a free name and taking it a single step.
var finalNameMu sync.Mutex

// outputPath returns the path a video is downloaded to.
func outputPath(dir, title, videoID, ext string) string {
	return filepath.Join(dir, fmt.Sprintf("%s [%s].%s", title, videoID, ext))
}

// dropVideoID renames a finished download to its plain title if that name is
// free, and returns the resulting path. Any problem leaves the file as it is.
func dropVideoID(path, videoID string) string {
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(filepath.Base(path), ext)
	title, found := strings.CutSuffix(stem, " ["+videoID+"]")
	if videoID == "" || !found || title == "" {
		return path
	}

	finalNameMu.Lock()
	defer finalNameMu.Unlock()

	dir := filepath.Dir(path)
	plain := filepath.Join(dir, title+ext)
	if _, err := os.Lstat(plain); !errors.Is(err, fs.ErrNotExist) {
		return path // Taken
	}
	if hasCompanionFiles(dir, stem, filepath.Base(path)) {
		return path // Players match subtitles by name, so keep them in step
	}
	if err := os.Rename(path, plain); err != nil {
		slog.Warn("could not drop video ID from filename", "path", path, "error", err)
		return path
	}
	return plain
}

// hasCompanionFiles reports whether dir holds other files named after stem,
// such as subtitles requested through extra yt-dlp flags.
func hasCompanionFiles(dir, stem, name string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	for _, entry := range entries {
		if entry.Name() != name && strings.HasPrefix(entry.Name(), stem+".") {
			return true
		}
	}
	return false
}

// setsOutputTemplate reports whether extra yt-dlp flags choose their own filename.
func setsOutputTemplate(flags []string) bool {
	for _, flag := range flags {
		if strings.HasPrefix(flag, "-o") || strings.HasPrefix(flag, "--output") {
			return true
		}
	}
	return false
}
