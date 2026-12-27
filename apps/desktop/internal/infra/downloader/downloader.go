package downloader

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ybdownloader/internal/core"
)

// Downloader implements core.Downloader using YouTube library and FFmpeg.
type Downloader struct {
	youtube       *YouTubeClient
	fs            core.FileSystem
	settings      func() (*core.Settings, error)
	ffmpegManager *FFmpegManager
}

// Config holds configuration for the downloader.
type Config struct {
	FFmpegPath string
}

// New sets up the downloader with FFmpeg for conversions.
func New(fs core.FileSystem, getSettings func() (*core.Settings, error)) (*Downloader, error) {
	return &Downloader{
		youtube:       NewYouTubeClient(),
		fs:            fs,
		settings:      getSettings,
		ffmpegManager: NewFFmpegManager(fs, getSettings, nil),
	}, nil
}

// getFFmpeg returns an FFmpeg instance, lazily looking up the path.
// This allows FFmpeg to be used even if it was installed after app startup.
func (d *Downloader) getFFmpeg() *FFmpeg {
	ffmpegPath, err := d.ffmpegManager.GetFFmpegPath()
	if err != nil {
		return nil
	}
	ffmpeg, err := NewFFmpeg(ffmpegPath)
	if err != nil {
		return nil
	}
	return ffmpeg
}

// FetchMetadata retrieves video metadata from YouTube.
func (d *Downloader) FetchMetadata(ctx context.Context, url string) (*core.VideoMetadata, error) {
	slog.Debug("fetching video metadata", "url", url)

	meta, err := d.youtube.FetchMetadata(ctx, url)
	if err != nil {
		slog.Error("failed to fetch metadata", "url", url, "error", err)
		return nil, err
	}

	slog.Info("metadata fetched successfully",
		"videoId", meta.ID,
		"title", meta.Title,
		"duration", meta.Duration,
	)
	return meta, nil
}

// Download downloads a video/audio from YouTube.
func (d *Downloader) Download(ctx context.Context, item *core.QueueItem, onProgress func(core.DownloadProgress)) error {
	slog.Info("starting download",
		"itemId", item.ID,
		"url", item.URL,
		"format", item.Format,
	)

	settings, err := d.settings()
	if err != nil {
		slog.Error("failed to load settings for download", "error", err)
		return err
	}

	// Get stream info
	stream, err := d.youtube.SelectStream(ctx, item.URL, item.Format, settings.DefaultAudioQuality, settings.DefaultVideoQuality)
	if err != nil {
		return fmt.Errorf("failed to select stream: %w", err)
	}

	// Prepare output path
	safeTitle := d.fs.SanitizeFilename(stream.Video.Title)
	tempDir, err := d.fs.GetTempDir()
	if err != nil {
		return fmt.Errorf("failed to get temp dir: %w", err)
	}

	// Determine file extensions
	downloadExt := getDownloadExtension(stream.Format.MimeType)
	finalExt := string(item.Format)

	tempPath := filepath.Join(tempDir, fmt.Sprintf("%s_%s.%s", item.ID, safeTitle, downloadExt))
	finalPath := outputPath(item.SavePath, safeTitle, stream.Video.ID, finalExt)

	// Ensure save directory exists
	if err := d.fs.EnsureDir(item.SavePath); err != nil {
		return fmt.Errorf("failed to create save directory: %w", err)
	}

	// Get stream reader
	reader, size, err := d.youtube.GetStream(ctx, stream.Video, stream.Format)
	if err != nil {
		return fmt.Errorf("failed to get stream: %w", err)
	}
	defer reader.Close() //nolint:errcheck // deferred close

	// Create temp file
	tempFile, err := os.Create(tempPath) //nolint:gosec // controlled path
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	defer func() {
		_ = tempFile.Close()    //nolint:errcheck // deferred close
		_ = os.Remove(tempPath) //nolint:errcheck // best-effort cleanup
	}()

	// Download with progress tracking
	if err := d.downloadWithProgress(ctx, reader, tempFile, size, item.ID, onProgress); err != nil {
		return err
	}
	_ = tempFile.Close() //nolint:errcheck // already handled in defer

	// Check if conversion is needed
	needsConversion := downloadExt != finalExt || (item.Format.IsAudioOnly() && !stream.IsAudioOnly)
	slog.Debug("download complete, checking conversion",
		"itemId", item.ID,
		"downloadExt", downloadExt,
		"finalExt", finalExt,
		"needsConversion", needsConversion,
	)

	// Get FFmpeg lazily - allows using FFmpeg that was installed after app startup
	ffmpeg := d.getFFmpeg()

	if needsConversion && ffmpeg != nil {
		slog.Info("starting conversion",
			"itemId", item.ID,
			"from", downloadExt,
			"to", finalExt,
		)

		// Report converting state
		onProgress(core.DownloadProgress{
			ItemID:  item.ID,
			State:   core.StateConverting,
			Percent: 0,
		})

		if err := ffmpeg.Convert(ctx, tempPath, finalPath, item.Format, settings.DefaultAudioQuality); err != nil {
			slog.Error("conversion failed", "itemId", item.ID, "error", err)
			return fmt.Errorf("conversion failed: %w", err)
		}

		slog.Info("conversion complete", "itemId", item.ID, "outputPath", finalPath)
	} else {
		// No conversion needed or FFmpeg not available - save with native format
		if needsConversion && ffmpeg == nil {
			slog.Warn("FFmpeg not available, saving in native format",
				"itemId", item.ID,
				"requestedFormat", finalExt,
				"actualFormat", downloadExt,
			)
			// Adjust final path to use the native extension
			finalPath = outputPath(item.SavePath, safeTitle, stream.Video.ID, downloadExt)
		}

		// Move the file
		if err := os.Rename(tempPath, finalPath); err != nil {
			slog.Debug("rename failed, trying copy", "error", err)
			// If rename fails (cross-device), try copy
			if err := copyFile(tempPath, finalPath); err != nil {
				slog.Error("failed to move/copy file", "itemId", item.ID, "error", err)
				return fmt.Errorf("failed to move file: %w", err)
			}
		}
	}

	// Update item with final path
	item.FilePath = finalPath
	slog.Info("download complete", "itemId", item.ID, "filePath", finalPath)

	return nil
}

func (d *Downloader) downloadWithProgress(ctx context.Context, reader io.Reader, writer io.Writer, totalSize int64, itemID string, onProgress func(core.DownloadProgress)) error {
	var downloaded int64
	buffer := make([]byte, 32*1024) // 32KB buffer
	lastReport := time.Now()
	startTime := time.Now()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		n, err := reader.Read(buffer)
		if n > 0 {
			if _, writeErr := writer.Write(buffer[:n]); writeErr != nil {
				return fmt.Errorf("write error: %w", writeErr)
			}
			downloaded += int64(n)

			// Report progress every 100ms
			if time.Since(lastReport) > 100*time.Millisecond {
				elapsed := time.Since(startTime).Seconds()
				speed := int64(0)
				if elapsed > 0 {
					speed = int64(float64(downloaded) / elapsed)
				}

				eta := int64(0)
				if speed > 0 && totalSize > 0 {
					remaining := totalSize - downloaded
					eta = remaining / speed
				}

				percent := float64(0)
				if totalSize > 0 {
					percent = float64(downloaded) / float64(totalSize) * 100
				}

				onProgress(core.DownloadProgress{
					ItemID:          itemID,
					State:           core.StateDownloading,
					Percent:         percent,
					DownloadedBytes: downloaded,
					TotalBytes:      totalSize,
					Speed:           speed,
					ETA:             eta,
				})

				lastReport = time.Now()
			}
		}

		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read error: %w", err)
		}
	}

	// Final progress report
	onProgress(core.DownloadProgress{
		ItemID:          itemID,
		State:           core.StateDownloading,
		Percent:         100,
		DownloadedBytes: downloaded,
		TotalBytes:      totalSize,
		Speed:           0,
		ETA:             0,
	})

	return nil
}

// outputPath includes the video ID so different videos that share a title don't
// overwrite each other. Matches the yt-dlp backend's naming.
func outputPath(dir, title, videoID, ext string) string {
	return filepath.Join(dir, fmt.Sprintf("%s [%s].%s", title, videoID, ext))
}

func getDownloadExtension(mimeType string) string {
	switch {
	case strings.Contains(mimeType, "mp4"):
		return "mp4"
	case strings.Contains(mimeType, "webm"):
		return "webm"
	case strings.Contains(mimeType, "audio/mp4"), strings.Contains(mimeType, "m4a"):
		return "m4a"
	case strings.Contains(mimeType, "audio/webm"):
		return "webm"
	default:
		return "mp4"
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src) //nolint:gosec // user-provided path is expected
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck // deferred close

	out, err := os.Create(dst) //nolint:gosec // user-provided path is expected
	if err != nil {
		return err
	}
	defer out.Close() //nolint:errcheck // deferred close

	_, err = io.Copy(out, in)
	return err
}
