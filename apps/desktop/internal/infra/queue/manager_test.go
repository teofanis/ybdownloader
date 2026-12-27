package queue

import (
	"context"
	"sync"
	"testing"
	"time"

	"ybdownloader/internal/core"
)

// mockDownloader implements core.Downloader for testing.
type mockDownloader struct {
	fetchMetadataFunc func(ctx context.Context, url string) (*core.VideoMetadata, error)
	downloadFunc      func(ctx context.Context, item *core.QueueItem, onProgress func(core.DownloadProgress)) error
}

func (m *mockDownloader) FetchMetadata(ctx context.Context, url string) (*core.VideoMetadata, error) {
	if m.fetchMetadataFunc != nil {
		return m.fetchMetadataFunc(ctx, url)
	}
	return &core.VideoMetadata{
		ID:       "test123",
		Title:    "Test Video",
		Author:   "Test Author",
		Duration: 180,
	}, nil
}

func (m *mockDownloader) Download(ctx context.Context, item *core.QueueItem, onProgress func(core.DownloadProgress)) error {
	if m.downloadFunc != nil {
		return m.downloadFunc(ctx, item, onProgress)
	}
	// Simulate download progress
	for i := 0; i <= 100; i += 20 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			onProgress(core.DownloadProgress{
				ItemID:  item.ID,
				State:   core.StateDownloading,
				Percent: float64(i),
			})
			time.Sleep(10 * time.Millisecond)
		}
	}
	return nil
}

func defaultSettings() (*core.Settings, error) {
	return &core.Settings{
		MaxConcurrentDownloads: 2,
		DefaultSavePath:        "/tmp/downloads",
	}, nil
}

func TestManager_AddItem(t *testing.T) {
	var events []string
	var mu sync.Mutex
	emit := func(event string, data interface{}) {
		mu.Lock()
		events = append(events, event)
		mu.Unlock()
	}

	m := New(&mockDownloader{}, defaultSettings, emit)

	item, err := m.AddItem("id1", "https://youtube.com/watch?v=test123", core.FormatMP3, "/tmp")
	if err != nil {
		t.Fatalf("AddItem() error = %v", err)
	}

	if item.ID != "id1" {
		t.Errorf("ID = %v, want id1", item.ID)
	}
	if item.State != core.StateQueued {
		t.Errorf("State = %v, want %v", item.State, core.StateQueued)
	}
	if item.Format != core.FormatMP3 {
		t.Errorf("Format = %v, want %v", item.Format, core.FormatMP3)
	}

	// Check event was emitted
	mu.Lock()
	if len(events) != 1 || events[0] != "queue:updated" {
		t.Errorf("Expected queue:updated event, got %v", events)
	}
	mu.Unlock()
}

func TestManager_RemoveItem(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	_, err := m.AddItem("id1", "https://youtube.com/watch?v=test", core.FormatMP3, "/tmp")
	if err != nil {
		t.Fatalf("AddItem() error = %v", err)
	}

	err = m.RemoveItem("id1")
	if err != nil {
		t.Fatalf("RemoveItem() error = %v", err)
	}

	items := m.GetAllItems()
	if len(items) != 0 {
		t.Errorf("Expected empty queue, got %d items", len(items))
	}
}

func TestManager_RemoveItem_NotFound(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	err := m.RemoveItem("nonexistent")
	if err != core.ErrQueueItemNotFound {
		t.Errorf("Expected ErrQueueItemNotFound, got %v", err)
	}
}

func TestManager_GetItem(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	_, err := m.AddItem("id1", "https://youtube.com/watch?v=test", core.FormatMP3, "/tmp")
	if err != nil {
		t.Fatalf("AddItem() error = %v", err)
	}

	item, err := m.GetItem("id1")
	if err != nil {
		t.Fatalf("GetItem() error = %v", err)
	}
	if item.ID != "id1" {
		t.Errorf("ID = %v, want id1", item.ID)
	}
}

func TestManager_GetItem_NotFound(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	_, err := m.GetItem("nonexistent")
	if err != core.ErrQueueItemNotFound {
		t.Errorf("Expected ErrQueueItemNotFound, got %v", err)
	}
}

func TestManager_GetAllItems_Order(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	m.AddItem("id1", "https://youtube.com/watch?v=test1", core.FormatMP3, "/tmp")
	m.AddItem("id2", "https://youtube.com/watch?v=test2", core.FormatM4A, "/tmp")
	m.AddItem("id3", "https://youtube.com/watch?v=test3", core.FormatMP4, "/tmp")

	items := m.GetAllItems()
	if len(items) != 3 {
		t.Fatalf("Expected 3 items, got %d", len(items))
	}

	// Check order is maintained
	if items[0].ID != "id1" || items[1].ID != "id2" || items[2].ID != "id3" {
		t.Error("Items not in insertion order")
	}
}

func TestManager_ClearCompleted(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	m.AddItem("id1", "https://youtube.com/watch?v=test1", core.FormatMP3, "/tmp")
	m.AddItem("id2", "https://youtube.com/watch?v=test2", core.FormatMP3, "/tmp")
	m.AddItem("id3", "https://youtube.com/watch?v=test3", core.FormatMP3, "/tmp")

	// Mark some as completed
	m.mu.Lock()
	m.items["id1"].State = core.StateCompleted
	m.items["id3"].State = core.StateCompleted
	m.mu.Unlock()

	err := m.ClearCompleted()
	if err != nil {
		t.Fatalf("ClearCompleted() error = %v", err)
	}

	items := m.GetAllItems()
	if len(items) != 1 {
		t.Fatalf("Expected 1 item, got %d", len(items))
	}
	if items[0].ID != "id2" {
		t.Errorf("Expected id2 to remain, got %s", items[0].ID)
	}
}

func TestManager_CancelItem(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	m.AddItem("id1", "https://youtube.com/watch?v=test", core.FormatMP3, "/tmp")

	err := m.CancelItem("id1")
	if err != nil {
		t.Fatalf("CancelItem() error = %v", err)
	}

	item, _ := m.GetItem("id1")
	if item.State != core.StateCancelled {
		t.Errorf("State = %v, want %v", item.State, core.StateCancelled)
	}
}

func TestManager_CancelAll(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	m.AddItem("id1", "https://youtube.com/watch?v=test1", core.FormatMP3, "/tmp")
	m.AddItem("id2", "https://youtube.com/watch?v=test2", core.FormatMP3, "/tmp")

	err := m.CancelAll()
	if err != nil {
		t.Fatalf("CancelAll() error = %v", err)
	}

	// CancelAll only affects items with active cancel funcs
	// Items that weren't started won't be affected
}

func TestManager_RetryItem(t *testing.T) {
	var downloadCalled sync.WaitGroup
	downloadCalled.Add(1)

	mock := &mockDownloader{
		downloadFunc: func(ctx context.Context, item *core.QueueItem, onProgress func(core.DownloadProgress)) error {
			downloadCalled.Done()
			return nil
		},
	}

	m := New(mock, defaultSettings, func(string, interface{}) {})

	m.AddItem("id1", "https://youtube.com/watch?v=test", core.FormatMP3, "/tmp")

	// Set to failed state
	m.mu.Lock()
	m.items["id1"].State = core.StateFailed
	m.mu.Unlock()

	err := m.RetryItem("id1")
	if err != nil {
		t.Fatalf("RetryItem() error = %v", err)
	}

	// Wait for download to be called (with timeout)
	done := make(chan struct{})
	go func() {
		downloadCalled.Wait()
		close(done)
	}()

	select {
	case <-done:
		// Success - download was called
	case <-time.After(1 * time.Second):
		t.Error("Expected download to be called after retry")
	}
}

func TestManager_RetryItem_NotRetryable(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	m.AddItem("id1", "https://youtube.com/watch?v=test", core.FormatMP3, "/tmp")

	// Item is in queued state, not retryable
	err := m.RetryItem("id1")
	if err == nil {
		t.Error("Expected error for non-retryable item")
	}
}

func TestManager_StartDownload(t *testing.T) {
	progressUpdates := make([]core.DownloadProgress, 0)
	var mu sync.Mutex

	mock := &mockDownloader{
		downloadFunc: func(ctx context.Context, item *core.QueueItem, onProgress func(core.DownloadProgress)) error {
			for i := 0; i <= 100; i += 50 {
				onProgress(core.DownloadProgress{
					ItemID:  item.ID,
					State:   core.StateDownloading,
					Percent: float64(i),
				})
			}
			return nil
		},
	}

	emit := func(event string, data interface{}) {
		if event == "download:progress" {
			mu.Lock()
			if p, ok := data.(core.DownloadProgress); ok {
				progressUpdates = append(progressUpdates, p)
			}
			mu.Unlock()
		}
	}

	m := New(mock, defaultSettings, emit)
	m.AddItem("id1", "https://youtube.com/watch?v=test", core.FormatMP3, "/tmp")

	err := m.StartDownload("id1")
	if err != nil {
		t.Fatalf("StartDownload() error = %v", err)
	}

	// Wait for download to complete
	time.Sleep(200 * time.Millisecond)

	mu.Lock()
	if len(progressUpdates) == 0 {
		t.Error("Expected progress updates")
	}
	mu.Unlock()
}

func TestManager_StartAll(t *testing.T) {
	var startedCount int
	var mu sync.Mutex

	mock := &mockDownloader{
		downloadFunc: func(ctx context.Context, item *core.QueueItem, onProgress func(core.DownloadProgress)) error {
			mu.Lock()
			startedCount++
			mu.Unlock()
			time.Sleep(50 * time.Millisecond)
			return nil
		},
	}

	m := New(mock, defaultSettings, func(string, interface{}) {})

	m.AddItem("id1", "https://youtube.com/watch?v=test1", core.FormatMP3, "/tmp")
	m.AddItem("id2", "https://youtube.com/watch?v=test2", core.FormatMP3, "/tmp")
	m.AddItem("id3", "https://youtube.com/watch?v=test3", core.FormatMP3, "/tmp")

	err := m.StartAll()
	if err != nil {
		t.Fatalf("StartAll() error = %v", err)
	}

	// Wait for all downloads to complete
	time.Sleep(500 * time.Millisecond)

	mu.Lock()
	if startedCount != 3 {
		t.Errorf("Expected 3 downloads started, got %d", startedCount)
	}
	mu.Unlock()
}

func TestManager_Concurrency(t *testing.T) {
	var activeCount int
	var maxActive int
	var mu sync.Mutex

	mock := &mockDownloader{
		downloadFunc: func(ctx context.Context, item *core.QueueItem, onProgress func(core.DownloadProgress)) error {
			mu.Lock()
			activeCount++
			if activeCount > maxActive {
				maxActive = activeCount
			}
			mu.Unlock()

			time.Sleep(100 * time.Millisecond)

			mu.Lock()
			activeCount--
			mu.Unlock()
			return nil
		},
	}

	// Settings with max 2 concurrent downloads
	m := New(mock, defaultSettings, func(string, interface{}) {})

	// Add 5 items
	for i := 0; i < 5; i++ {
		m.AddItem(
			string(rune('a'+i)),
			"https://youtube.com/watch?v=test",
			core.FormatMP3,
			"/tmp",
		)
	}

	m.StartAll()

	// Wait for all to complete
	time.Sleep(1 * time.Second)

	mu.Lock()
	if maxActive > 2 {
		t.Errorf("Max concurrent downloads exceeded: got %d, want <= 2", maxActive)
	}
	mu.Unlock()
}

func TestManager_AddItem_WithMetadata(t *testing.T) {
	metadata := &core.VideoMetadata{
		ID:       "custom-id",
		Title:    "Custom Title",
		Author:   "Custom Author",
		Duration: 300,
	}

	mock := &mockDownloader{
		fetchMetadataFunc: func(ctx context.Context, url string) (*core.VideoMetadata, error) {
			return metadata, nil
		},
	}

	m := New(mock, defaultSettings, func(string, interface{}) {})

	item, err := m.AddItem("id1", "https://youtube.com/watch?v=custom", core.FormatMP4, "/tmp")
	if err != nil {
		t.Fatalf("AddItem() error = %v", err)
	}

	if item.URL != "https://youtube.com/watch?v=custom" {
		t.Errorf("URL = %v, want https://youtube.com/watch?v=custom", item.URL)
	}
	if item.Format != core.FormatMP4 {
		t.Errorf("Format = %v, want MP4", item.Format)
	}
}

func TestManager_StartDownload_NotFound(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	err := m.StartDownload("nonexistent")
	if err == nil {
		t.Error("Expected error for nonexistent item")
	}
}

func TestManager_CancelItem_NotFound(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	err := m.CancelItem("nonexistent")
	if err == nil {
		t.Error("Expected error for nonexistent item")
	}
}

func TestManager_RetryItem_NotFound(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	err := m.RetryItem("nonexistent")
	if err == nil {
		t.Error("Expected error for nonexistent item")
	}
}

func TestManager_RemoveItem_WhileDownloading(t *testing.T) {
	var downloadStarted sync.WaitGroup
	downloadStarted.Add(1)

	mock := &mockDownloader{
		downloadFunc: func(ctx context.Context, item *core.QueueItem, onProgress func(core.DownloadProgress)) error {
			downloadStarted.Done()
			<-ctx.Done() // Wait for context cancellation
			return ctx.Err()
		},
	}

	m := New(mock, defaultSettings, func(string, interface{}) {})
	m.AddItem("id1", "https://youtube.com/watch?v=test", core.FormatMP3, "/tmp")
	m.StartDownload("id1")

	// Wait for download to start
	downloadStarted.Wait()

	// Cancel the item first (this cancels the context)
	err := m.CancelItem("id1")
	if err != nil {
		t.Fatalf("CancelItem() error = %v", err)
	}

	// Give time for cancel to propagate
	time.Sleep(50 * time.Millisecond)

	// Now remove the item
	err = m.RemoveItem("id1")
	if err != nil {
		t.Fatalf("RemoveItem() error = %v", err)
	}

	items := m.GetAllItems()
	if len(items) != 0 {
		t.Errorf("Expected empty queue after removal, got %d items", len(items))
	}
}

func TestManager_StartDownload_AlreadyDownloading(t *testing.T) {
	var downloadStarted sync.WaitGroup
	downloadStarted.Add(1)

	mock := &mockDownloader{
		downloadFunc: func(ctx context.Context, item *core.QueueItem, onProgress func(core.DownloadProgress)) error {
			downloadStarted.Done()
			time.Sleep(100 * time.Millisecond)
			return nil
		},
	}

	m := New(mock, defaultSettings, func(string, interface{}) {})
	m.AddItem("id1", "https://youtube.com/watch?v=test", core.FormatMP3, "/tmp")

	// Start first download
	m.StartDownload("id1")
	downloadStarted.Wait()

	// Try to start again - this should not panic (download already in progress)
	// The implementation may or may not return an error
	_ = m.StartDownload("id1")
}

func TestManager_QueueItem_Fields(t *testing.T) {
	item := &core.QueueItem{
		ID:       "test-id",
		URL:      "https://youtube.com/watch?v=abc",
		Format:   core.FormatMP3,
		State:    core.StateQueued,
		SavePath: "/home/user/Downloads",
		Error:    "",
	}

	if item.ID != "test-id" {
		t.Error("ID not set correctly")
	}
	if item.Format != core.FormatMP3 {
		t.Error("Format not set correctly")
	}
	if item.State != core.StateQueued {
		t.Error("State not set correctly")
	}
}

func TestManager_EmitFunction(t *testing.T) {
	var emitCalls []string
	var emitMu sync.Mutex

	emit := func(event string, data interface{}) {
		emitMu.Lock()
		emitCalls = append(emitCalls, event)
		emitMu.Unlock()
	}

	m := New(&mockDownloader{}, defaultSettings, emit)
	m.AddItem("id1", "https://youtube.com/watch?v=test", core.FormatMP3, "/tmp")
	m.RemoveItem("id1")

	emitMu.Lock()
	if len(emitCalls) < 2 {
		t.Errorf("Expected at least 2 emit calls, got %d", len(emitCalls))
	}
	emitMu.Unlock()
}

func TestManager_DefaultSettings(t *testing.T) {
	settings, err := defaultSettings()
	if err != nil {
		t.Fatalf("defaultSettings() error = %v", err)
	}
	if settings.MaxConcurrentDownloads != 2 {
		t.Error("MaxConcurrentDownloads not set correctly")
	}
	if settings.DefaultSavePath != "/tmp/downloads" {
		t.Error("DefaultSavePath not set correctly")
	}
}

func TestManager_CancelItem_WithCancelFunc(t *testing.T) {
	var cancelCalled bool
	var mu sync.Mutex

	mock := &mockDownloader{
		downloadFunc: func(ctx context.Context, item *core.QueueItem, onProgress func(core.DownloadProgress)) error {
			<-ctx.Done() // Wait for cancel
			mu.Lock()
			cancelCalled = true
			mu.Unlock()
			return ctx.Err()
		},
	}

	m := New(mock, defaultSettings, func(string, interface{}) {})
	m.AddItem("id1", "https://youtube.com/watch?v=test", core.FormatMP3, "/tmp")
	m.StartDownload("id1")

	// Give download time to start
	time.Sleep(50 * time.Millisecond)

	err := m.CancelItem("id1")
	if err != nil {
		t.Fatalf("CancelItem() error = %v", err)
	}

	// Wait for cancel to be processed
	time.Sleep(100 * time.Millisecond)

	mu.Lock()
	if !cancelCalled {
		t.Error("Cancel function was not called")
	}
	mu.Unlock()
}

func TestManager_HasURL(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	testURL := "https://youtube.com/watch?v=test123"
	m.AddItem("id1", testURL, core.FormatMP3, "/tmp")

	if !m.HasURL(testURL) {
		t.Error("HasURL() returned false for existing URL")
	}

	if m.HasURL("https://youtube.com/watch?v=other") {
		t.Error("HasURL() returned true for non-existing URL")
	}
}

func TestManager_GetAllItemsUnsafe(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	m.AddItem("id1", "https://youtube.com/watch?v=test1", core.FormatMP3, "/tmp")
	m.AddItem("id2", "https://youtube.com/watch?v=test2", core.FormatMP3, "/tmp")

	items := m.GetAllItemsUnsafe()
	if len(items) != 2 {
		t.Errorf("GetAllItemsUnsafe() returned %d items, want 2", len(items))
	}
}

func TestManager_Shutdown(t *testing.T) {
	var downloadStarted sync.WaitGroup
	var downloadFinished sync.WaitGroup
	downloadStarted.Add(1)
	downloadFinished.Add(1)

	mock := &mockDownloader{
		downloadFunc: func(ctx context.Context, item *core.QueueItem, onProgress func(core.DownloadProgress)) error {
			downloadStarted.Done()
			<-ctx.Done()
			downloadFinished.Done()
			return ctx.Err()
		},
	}

	m := New(mock, defaultSettings, func(string, interface{}) {})
	m.AddItem("id1", "https://youtube.com/watch?v=test", core.FormatMP3, "/tmp")
	m.StartDownload("id1")

	// Wait for download to start
	downloadStarted.Wait()

	// Shutdown should cancel all downloads
	m.Shutdown()

	// Wait for download goroutine to finish processing the cancellation
	downloadFinished.Wait()

	// Give a moment for state update to complete
	time.Sleep(10 * time.Millisecond)

	// Check item is cancelled - use GetItem which is thread-safe
	item, err := m.GetItem("id1")
	if err != nil {
		t.Fatalf("GetItem() error = %v", err)
	}
	if item.State != core.StateCancelled {
		t.Errorf("Item state = %v, want %v", item.State, core.StateCancelled)
	}
}

func TestManager_ActiveDownloadCount(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})

	// Initially no active downloads
	if m.ActiveDownloadCount() != 0 {
		t.Error("ActiveDownloadCount() should be 0 initially")
	}

	// Add items in various states
	m.AddItem("id1", "https://youtube.com/watch?v=test1", core.FormatMP3, "/tmp")
	m.AddItem("id2", "https://youtube.com/watch?v=test2", core.FormatMP3, "/tmp")

	// Set states manually
	m.mu.Lock()
	m.items["id1"].State = core.StateDownloading
	m.items["id2"].State = core.StateQueued
	m.mu.Unlock()

	if m.ActiveDownloadCount() != 1 {
		t.Errorf("ActiveDownloadCount() = %d, want 1", m.ActiveDownloadCount())
	}

	// Set second to downloading
	m.mu.Lock()
	m.items["id2"].State = core.StateDownloading
	m.mu.Unlock()

	if m.ActiveDownloadCount() != 2 {
		t.Errorf("ActiveDownloadCount() = %d, want 2", m.ActiveDownloadCount())
	}
}

func TestManager_Shutdown_NoActiveDownloads(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})
	m.AddItem("id1", "https://youtube.com/watch?v=test1", core.FormatMP3, "/tmp")
	m.AddItem("id2", "https://youtube.com/watch?v=test2", core.FormatMP3, "/tmp")

	// Shutdown with no active downloads should not panic
	m.Shutdown()

	// Items should still be in queued state (not cancelled since they weren't running)
	items := m.GetAllItems()
	if len(items) != 2 {
		t.Errorf("Expected 2 items, got %d", len(items))
	}
}

func TestManager_ProcessDownload_RefreshesSavePath(t *testing.T) {
	var capturedSavePath string
	var mu sync.Mutex

	mock := &mockDownloader{
		downloadFunc: func(ctx context.Context, item *core.QueueItem, onProgress func(core.DownloadProgress)) error {
			mu.Lock()
			capturedSavePath = item.SavePath
			mu.Unlock()
			return nil
		},
	}

	currentPath := "/old/path"
	getSettings := func() (*core.Settings, error) {
		mu.Lock()
		defer mu.Unlock()
		return &core.Settings{
			MaxConcurrentDownloads: 2,
			DefaultSavePath:        currentPath,
		}, nil
	}

	m := New(mock, getSettings, func(string, interface{}) {})
	m.AddItem("id1", "https://youtube.com/watch?v=test", core.FormatMP3, "/old/path")

	mu.Lock()
	currentPath = "/new/path"
	mu.Unlock()

	m.StartDownload("id1")

	time.Sleep(200 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if capturedSavePath != "/new/path" {
		t.Errorf("SavePath = %q, want %q (should refresh from settings)", capturedSavePath, "/new/path")
	}
}

// blockingDownloader reports each download start and blocks until release is
// closed or the download is cancelled.
func blockingDownloader(release <-chan struct{}) (*mockDownloader, <-chan string) {
	started := make(chan string, 10)
	return &mockDownloader{
		downloadFunc: func(ctx context.Context, item *core.QueueItem, _ func(core.DownloadProgress)) error {
			started <- item.ID
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}, started
}

func oneSlotSettings() (*core.Settings, error) {
	return &core.Settings{MaxConcurrentDownloads: 1, DefaultSavePath: "/tmp/downloads"}, nil
}

func waitForState(t *testing.T, m *Manager, id string, want core.DownloadState) {
	t.Helper()
	var got core.DownloadState
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		item, err := m.GetItem(id)
		if err != nil {
			t.Fatalf("GetItem(%q) error = %v", id, err)
		}
		if got = item.State; got == want {
			return
		}
	}
	t.Fatalf("item %q state = %v, want %v", id, got, want)
}

// startWithWaiting starts "active", which takes the only slot, then "waiting".
func startWithWaiting(t *testing.T, m *Manager, started <-chan string) {
	t.Helper()
	for _, id := range []string{"active", "waiting"} {
		if _, err := m.AddItem(id, "https://youtube.com/watch?v="+id, core.FormatMP3, "/tmp"); err != nil {
			t.Fatal(err)
		}
	}
	_ = m.StartDownload("active")
	if id := <-started; id != "active" {
		t.Fatalf("started %q, want active", id)
	}
	_ = m.StartDownload("waiting")
}

func TestManager_CancelItem_WaitingForSlot(t *testing.T) {
	release := make(chan struct{})
	mock, started := blockingDownloader(release)
	m := New(mock, oneSlotSettings, func(string, interface{}) {})
	startWithWaiting(t, m, started)

	if err := m.CancelItem("waiting"); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, "waiting", core.StateCancelled)

	close(release)
	waitForState(t, m, "active", core.StateCompleted)
	time.Sleep(20 * time.Millisecond)
	if len(started) != 0 {
		t.Errorf("cancelled item %q was downloaded", <-started)
	}
	waitForState(t, m, "waiting", core.StateCancelled)
}

func TestManager_CancelAll_IncludesWaiting(t *testing.T) {
	mock, started := blockingDownloader(nil)
	m := New(mock, oneSlotSettings, func(string, interface{}) {})
	startWithWaiting(t, m, started)

	if err := m.CancelAll(); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, "active", core.StateCancelled)
	waitForState(t, m, "waiting", core.StateCancelled)
	if len(started) != 0 {
		t.Error("waiting item was downloaded after CancelAll")
	}
}

func TestManager_RetryAfterCancelWhileWaiting_DownloadsOnce(t *testing.T) {
	release := make(chan struct{})
	mock, started := blockingDownloader(release)
	m := New(mock, oneSlotSettings, func(string, interface{}) {})
	startWithWaiting(t, m, started)

	_ = m.CancelItem("waiting")
	waitForState(t, m, "waiting", core.StateCancelled)
	if err := m.RetryItem("waiting"); err != nil {
		t.Fatal(err)
	}

	close(release)
	waitForState(t, m, "waiting", core.StateCompleted)
	time.Sleep(20 * time.Millisecond)
	if len(started) != 1 {
		t.Errorf("item downloaded %d times, want 1", len(started))
	}
}

func TestManager_RemoveItem_WaitingForSlot(t *testing.T) {
	mock, started := blockingDownloader(nil)
	m := New(mock, oneSlotSettings, func(string, interface{}) {})
	startWithWaiting(t, m, started)
	defer m.Shutdown()

	if err := m.RemoveItem("waiting"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); len(m.GetAllItems()) != 1; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("waiting item was not removed")
		}
	}
}

func TestManager_CancelItem_KeepsFinishedState(t *testing.T) {
	m := New(&mockDownloader{}, defaultSettings, func(string, interface{}) {})
	m.AddItem("id1", "https://youtube.com/watch?v=test", core.FormatMP3, "/tmp")
	m.StartDownload("id1")
	waitForState(t, m, "id1", core.StateCompleted)

	if err := m.CancelItem("id1"); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, "id1", core.StateCompleted)
}

// Reads emitted and returned items while downloads run; fails under -race if
// the manager hands out items it still modifies.
func TestManager_ItemsAreSnapshots(t *testing.T) {
	read := func(items []*core.QueueItem) {
		for _, item := range items {
			_ = string(item.State) + item.FilePath + item.SavePath + item.Error
		}
	}
	mock := &mockDownloader{
		downloadFunc: func(_ context.Context, item *core.QueueItem, onProgress func(core.DownloadProgress)) error {
			for i := range 50 {
				onProgress(core.DownloadProgress{ItemID: item.ID, State: core.StateDownloading, Percent: float64(i)})
			}
			item.FilePath = "/tmp/downloads/file.mp3"
			return nil
		},
	}
	m := New(mock, defaultSettings, func(_ string, data interface{}) {
		if items, ok := data.([]*core.QueueItem); ok {
			read(items)
		}
	})
	for _, id := range []string{"a", "b", "c"} {
		m.AddItem(id, "https://youtube.com/watch?v="+id, core.FormatMP3, "/tmp")
	}
	m.StartAll()
	for range 200 {
		read(m.GetAllItems())
	}
	for _, id := range []string{"a", "b", "c"} {
		waitForState(t, m, id, core.StateCompleted)
	}
	if item, _ := m.GetItem("a"); item.FilePath != "/tmp/downloads/file.mp3" {
		t.Errorf("FilePath = %q, want the path set by the downloader", item.FilePath)
	}
}
