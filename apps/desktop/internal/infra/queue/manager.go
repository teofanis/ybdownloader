package queue

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"ybdownloader/internal/core"
)

// Manager controls the download queue and concurrency.
type Manager struct {
	mu         sync.RWMutex
	items      map[string]*core.QueueItem
	order      []string // Maintains insertion order
	downloader core.Downloader
	settings   func() (*core.Settings, error)
	emit       func(event string, data interface{})

	// Concurrency control
	downloadSlots chan struct{}
	runs          map[string]*run // Started items, including those waiting for a slot
}

// run tracks one started download until it has fully stopped. An item has a run
// exactly while its state is active, so it can never be processed twice at once.
type run struct {
	ctx        context.Context
	cancel     context.CancelFunc
	removeItem bool // Remove the item once the run has stopped
}

// New creates a queue manager that handles concurrent downloads.
func New(downloader core.Downloader, getSettings func() (*core.Settings, error), emit func(string, interface{})) *Manager {
	settings, _ := getSettings()
	maxConcurrent := 2
	if settings != nil {
		maxConcurrent = settings.MaxConcurrentDownloads
	}

	return &Manager{
		items:         make(map[string]*core.QueueItem),
		order:         make([]string, 0),
		downloader:    downloader,
		settings:      getSettings,
		emit:          emit,
		downloadSlots: make(chan struct{}, maxConcurrent),
		runs:          make(map[string]*run),
	}
}

// AddItem adds a new item to the queue.
// Returns error if URL already exists in queue.
func (m *Manager) AddItem(id, url string, format core.Format, savePath string) (*core.QueueItem, error) {
	m.mu.Lock()

	// Check for duplicate URL
	for _, item := range m.items {
		if item.URL == url {
			m.mu.Unlock()
			slog.Debug("duplicate URL rejected", "url", url)
			return nil, fmt.Errorf("URL already in queue")
		}
	}

	slog.Info("adding item to queue", "id", id, "url", url, "format", format)
	item := core.NewQueueItem(id, url, format, savePath)
	m.items[id] = item
	m.order = append(m.order, id)
	added := *item
	items := m.getAllItemsLocked()
	m.mu.Unlock()

	m.emitQueueUpdate(items)
	return &added, nil
}

// HasURL checks if a URL already exists in the queue.
func (m *Manager) HasURL(url string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, item := range m.items {
		if item.URL == url {
			return true
		}
	}
	return false
}

// RemoveItem removes an item from the queue.
// If the item is actively downloading, it will be cancelled and then removed.
func (m *Manager) RemoveItem(id string) error {
	m.mu.Lock()

	item, exists := m.items[id]
	if !exists {
		m.mu.Unlock()
		return core.ErrQueueItemNotFound
	}

	// Cancel if started, and remove once it has stopped
	if r, ok := m.runs[id]; ok {
		r.removeItem = true
		cancelRunLocked(r, item)
		items := m.getAllItemsLocked()
		m.mu.Unlock()

		m.emitQueueUpdate(items)
		return nil
	}

	// Not actively downloading, remove immediately
	delete(m.items, id)
	m.removeFromOrder(id)
	items := m.getAllItemsLocked()
	m.mu.Unlock()

	m.emitQueueUpdate(items)
	return nil
}

// cancelRunLocked stops a run (caller must hold lock).
// The item becomes cancelled once the run has stopped.
func cancelRunLocked(r *run, item *core.QueueItem) {
	item.State = core.StateCancelRequested
	item.UpdatedAt = time.Now()
	r.cancel()
}

// GetItem returns a snapshot of a specific queue item.
func (m *Manager) GetItem(id string) (*core.QueueItem, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	item, exists := m.items[id]
	if !exists {
		return nil, core.ErrQueueItemNotFound
	}
	snapshot := *item
	return &snapshot, nil
}

// GetAllItems returns all queue items in order.
func (m *Manager) GetAllItems() []*core.QueueItem {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.getAllItemsLocked()
}

// getAllItemsLocked returns snapshots of all items (caller must hold lock).
// Copies are returned because callers read them after the lock is released.
func (m *Manager) getAllItemsLocked() []*core.QueueItem {
	result := make([]*core.QueueItem, 0, len(m.order))
	for _, id := range m.order {
		if item, ok := m.items[id]; ok {
			snapshot := *item
			result = append(result, &snapshot)
		}
	}
	return result
}

// StartDownload starts downloading a specific item.
func (m *Manager) StartDownload(id string) error {
	m.mu.Lock()
	item, exists := m.items[id]
	if !exists {
		m.mu.Unlock()
		return core.ErrQueueItemNotFound
	}

	if _, running := m.runs[id]; running {
		m.mu.Unlock()
		return nil // Already started
	}

	// Register the run before waiting for a slot so it can be cancelled there
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{ctx: ctx, cancel: cancel}
	m.runs[id] = r
	item.State = core.StateFetchingMetadata
	item.UpdatedAt = time.Now()
	items := m.getAllItemsLocked()
	m.mu.Unlock()

	m.emitQueueUpdate(items)
	go m.processDownload(id, r)
	return nil
}

// StartAll starts all queued items.
func (m *Manager) StartAll() error {
	m.mu.RLock()
	ids := make([]string, 0)
	for _, id := range m.order {
		if item, ok := m.items[id]; ok {
			if item.State == core.StateQueued || item.State == core.StateReady {
				ids = append(ids, id)
			}
		}
	}
	m.mu.RUnlock()

	for _, id := range ids {
		if err := m.StartDownload(id); err != nil {
			// Log but continue with others
			continue
		}
	}
	return nil
}

// CancelItem cancels a specific download.
func (m *Manager) CancelItem(id string) error {
	m.mu.Lock()

	item, exists := m.items[id]
	if !exists {
		m.mu.Unlock()
		return core.ErrQueueItemNotFound
	}

	if r, ok := m.runs[id]; ok {
		cancelRunLocked(r, item)
		items := m.getAllItemsLocked()
		m.mu.Unlock()

		m.emitQueueUpdate(items)
		return nil
	}

	if item.State.IsTerminal() {
		m.mu.Unlock()
		return nil // Already finished
	}

	// Not started, just mark as cancelled
	item.State = core.StateCancelled
	item.UpdatedAt = time.Now()
	items := m.getAllItemsLocked()
	m.mu.Unlock()

	m.emitQueueUpdate(items)
	return nil
}

// CancelAll cancels all started downloads, including those waiting for a slot.
func (m *Manager) CancelAll() error {
	m.mu.Lock()

	for id, r := range m.runs {
		cancelRunLocked(r, m.items[id])
	}
	items := m.getAllItemsLocked()
	m.mu.Unlock()

	m.emitQueueUpdate(items)
	return nil
}

// RetryItem retries a failed download.
func (m *Manager) RetryItem(id string) error {
	m.mu.Lock()
	item, exists := m.items[id]
	if !exists {
		m.mu.Unlock()
		return core.ErrQueueItemNotFound
	}

	if item.State != core.StateFailed && item.State != core.StateCancelled {
		m.mu.Unlock()
		return fmt.Errorf("item is not in a retryable state")
	}

	item.State = core.StateQueued
	item.Error = ""
	item.UpdatedAt = time.Now()
	items := m.getAllItemsLocked()
	m.mu.Unlock()

	m.emitQueueUpdate(items)
	return m.StartDownload(id)
}

// ClearCompleted removes all completed items.
func (m *Manager) ClearCompleted() error {
	m.mu.Lock()

	toRemove := make([]string, 0)
	for _, id := range m.order {
		if item, ok := m.items[id]; ok && item.State == core.StateCompleted {
			toRemove = append(toRemove, id)
		}
	}

	for _, id := range toRemove {
		delete(m.items, id)
		m.removeFromOrder(id)
	}

	items := m.getAllItemsLocked()
	m.mu.Unlock()

	m.emitQueueUpdate(items)
	return nil
}

// FetchMetadata fetches metadata for an item.
func (m *Manager) FetchMetadata(ctx context.Context, id string) error {
	m.mu.RLock()
	item, exists := m.items[id]
	if !exists {
		m.mu.RUnlock()
		return core.ErrQueueItemNotFound
	}
	url := item.URL
	m.mu.RUnlock()

	metadata, err := m.downloader.FetchMetadata(ctx, url)
	if err != nil {
		return err
	}

	m.mu.Lock()
	if item, ok := m.items[id]; ok {
		item.Metadata = metadata
		item.UpdatedAt = time.Now()
	}
	items := m.getAllItemsLocked()
	m.mu.Unlock()

	m.emitQueueUpdate(items)
	return nil
}

func (m *Manager) processDownload(id string, r *run) {
	filePath, err := m.runDownload(r.ctx, id)
	m.finishRun(id, r, filePath, err)
}

// runDownload waits for a slot and downloads the item, returning the file path.
func (m *Manager) runDownload(ctx context.Context, id string) (string, error) {
	select {
	case m.downloadSlots <- struct{}{}:
		defer func() { <-m.downloadSlots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}

	// Both cases may have been ready
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	item, err := m.GetItem(id)
	if err != nil {
		return "", err
	}

	// Fetch metadata if not present
	if item.Metadata == nil {
		m.updateRunState(ctx, id, core.StateFetchingMetadata)
		if err := m.FetchMetadata(ctx, id); err != nil {
			return "", err
		}
	}

	// Refresh save path from current settings so changes after enqueue take effect
	settings, settingsErr := m.settings()
	m.mu.Lock()
	if i, ok := m.items[id]; ok && settingsErr == nil && settings.DefaultSavePath != "" {
		i.SavePath = settings.DefaultSavePath
	}
	m.mu.Unlock()

	m.updateRunState(ctx, id, core.StateDownloading)

	// The downloader gets its own copy, which it may modify without the lock
	item, err = m.GetItem(id)
	if err != nil {
		return "", err
	}

	err = m.downloader.Download(ctx, item, func(progress core.DownloadProgress) {
		m.mu.Lock()
		if ctx.Err() != nil {
			m.mu.Unlock()
			return // Don't overwrite the cancelled state with late progress
		}
		if i, ok := m.items[id]; ok {
			i.State = progress.State
			i.UpdatedAt = time.Now()
		}
		m.mu.Unlock()

		m.emit("download:progress", progress)
	})
	return item.FilePath, err
}

// finishRun records the outcome and ends the run in one step, so the item can't
// be retried or removed while the old run still exists.
func (m *Manager) finishRun(id string, r *run, filePath string, err error) {
	m.mu.Lock()
	if item, ok := m.items[id]; ok {
		switch {
		case err == nil:
			item.State = core.StateCompleted
			item.FilePath = filePath
		case r.ctx.Err() != nil:
			item.State = core.StateCancelled
		default:
			item.State = core.StateFailed
			item.Error = err.Error()
		}
		item.UpdatedAt = time.Now()
	}
	r.cancel()
	delete(m.runs, id)

	if r.removeItem {
		delete(m.items, id)
		m.removeFromOrder(id)
	}
	items := m.getAllItemsLocked()
	m.mu.Unlock()

	m.emitQueueUpdate(items)
	if err == nil {
		m.emit("download:complete", map[string]string{"itemId": id, "filePath": filePath})
	}
}

// updateRunState sets the state of a running item unless it has been cancelled.
func (m *Manager) updateRunState(ctx context.Context, id string, state core.DownloadState) {
	m.mu.Lock()
	if item, ok := m.items[id]; ok && ctx.Err() == nil {
		item.State = state
		item.Error = ""
		item.UpdatedAt = time.Now()
	}
	items := m.getAllItemsLocked()
	m.mu.Unlock()

	m.emitQueueUpdate(items)
}

func (m *Manager) removeFromOrder(id string) {
	for i, oid := range m.order {
		if oid == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			return
		}
	}
}

func (m *Manager) emitQueueUpdate(items []*core.QueueItem) {
	if m.emit != nil {
		m.emit("queue:updated", items)
	}
}

// GetAllItemsUnsafe returns items without locking (for use when already locked).
//
// Deprecated: Use getAllItemsLocked instead.
func (m *Manager) GetAllItemsUnsafe() []*core.QueueItem {
	return m.getAllItemsLocked()
}

// Shutdown gracefully stops all active downloads.
// Should be called during application shutdown.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	defer m.mu.Unlock()

	for id, r := range m.runs {
		cancelRunLocked(r, m.items[id])
	}
}

// ActiveDownloadCount returns the number of currently active downloads.
func (m *Manager) ActiveDownloadCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	count := 0
	for _, item := range m.items {
		if item.State.IsActive() {
			count++
		}
	}
	return count
}
