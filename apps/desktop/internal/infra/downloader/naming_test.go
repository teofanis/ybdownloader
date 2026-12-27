package downloader

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDropVideoID(t *testing.T) {
	tests := []struct {
		name     string
		file     string
		existing string
		want     string
	}{
		{"name is free", "Song [abc].mp3", "", "Song.mp3"},
		{"name is taken", "Song [abc].mp3", "Song.mp3", "Song [abc].mp3"},
		{"other format is not a clash", "Song [abc].mp3", "Song.mp4", "Song.mp3"},
		{"brackets and dots in title", "Vol. 1 [Live] [abc].mp3", "", "Vol. 1 [Live].mp3"},
		{"has subtitles", "Song [abc].mp4", "Song [abc].en.vtt", "Song [abc].mp4"},
		{"no ID in name", "Song.mp3", "", "Song.mp3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, tt.file)
			writeFile(t, path, "new")
			if tt.existing != "" {
				writeFile(t, filepath.Join(dir, tt.existing), "old")
			}

			got := dropVideoID(path, "abc")

			if want := filepath.Join(dir, tt.want); got != want {
				t.Fatalf("dropVideoID() = %q, want %q", got, want)
			}
			if data, _ := os.ReadFile(got); string(data) != "new" {
				t.Errorf("content = %q, want the new download", data)
			}
			if tt.existing != "" {
				if data, _ := os.ReadFile(filepath.Join(dir, tt.existing)); string(data) != "old" {
					t.Errorf("existing file was changed to %q", data)
				}
			}
		})
	}
}

func TestDropVideoID_ConcurrentSameTitle(t *testing.T) {
	dir := t.TempDir()
	ids := []string{"a", "b", "c", "d", "e", "f"}
	var wg sync.WaitGroup
	for _, id := range ids {
		path := outputPath(dir, "Same", id, "mp4")
		writeFile(t, path, id)
		wg.Go(func() { dropVideoID(path, id) })
	}
	wg.Wait()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(ids) {
		t.Errorf("%d files left, want %d", len(entries), len(ids))
	}
	if _, err := os.Stat(filepath.Join(dir, "Same.mp4")); err != nil {
		t.Errorf("no download got the plain name: %v", err)
	}
}

func TestSetsOutputTemplate(t *testing.T) {
	for _, flags := range [][]string{{"-o", "x"}, {"-ox"}, {"--output=x"}, {"--embed-subs", "--output", "x"}} {
		if !setsOutputTemplate(flags) {
			t.Errorf("setsOutputTemplate(%q) = false, want true", flags)
		}
	}
	if setsOutputTemplate([]string{"--embed-subs"}) {
		t.Error("setsOutputTemplate() = true without an output flag")
	}
}
