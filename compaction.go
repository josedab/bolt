package bolt

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"
)

// CompactionStats contains metrics about the database's compaction status.
type CompactionStats struct {
	// FreePageRatio is the ratio of free pages to total pages
	FreePageRatio float64

	// FragmentationIdx is a measure of page scatter (0.0 = contiguous, 1.0 = maximally fragmented)
	FragmentationIdx float64

	// LastCompaction is the time of the last compaction
	LastCompaction time.Time

	// FileSize is the current on-disk file size in bytes
	FileSize int64

	// UsedSize is the approximate size of actual data in bytes
	UsedSize int64

	// TotalPages is the total number of pages in the database
	TotalPages int64

	// FreePages is the number of free pages available for reuse
	FreePages int64
}

// CompactionOptions configures automatic compaction behavior.
type CompactionOptions struct {
	// FreePageThreshold triggers compaction when free pages exceed this ratio (0.0-1.0)
	// Default: 0.5 (50%)
	FreePageThreshold float64

	// MinInterval is the minimum interval between compactions
	// Default: 1 hour
	MinInterval time.Duration

	// MinSize is the minimum database size to consider compaction
	// Default: 10 MB
	MinSize int64

	// AutoCompact enables automatic background compaction
	// Default: false
	AutoCompact bool
}

// DefaultCompactionOptions returns the default compaction options.
func DefaultCompactionOptions() CompactionOptions {
	return CompactionOptions{
		FreePageThreshold: 0.5,
		MinInterval:       time.Hour,
		MinSize:           10 * 1024 * 1024, // 10 MB
		AutoCompact:       false,
	}
}

// compactionState holds the state for automatic compaction.
type compactionState struct {
	mu             sync.Mutex
	running        bool
	lastCompaction time.Time
	cancel         context.CancelFunc
}

// CompactionStats returns statistics about the database's compaction status.
func (db *DB) CompactionStats() CompactionStats {
	db.metalock.Lock()
	defer db.metalock.Unlock()

	if !db.opened {
		return CompactionStats{}
	}

	stats := db.Stats()
	totalPages := int64(db.meta().pgid)
	freePages := int64(stats.FreePageN + stats.PendingPageN)

	// Get file size
	var fileSize int64
	if info, err := os.Stat(db.path); err == nil {
		fileSize = info.Size()
	}

	// Calculate free page ratio
	var freePageRatio float64
	if totalPages > 0 {
		freePageRatio = float64(freePages) / float64(totalPages)
	}

	// Calculate used size
	usedPages := totalPages - freePages
	usedSize := usedPages * int64(db.pageSize)

	return CompactionStats{
		FreePageRatio:    freePageRatio,
		FragmentationIdx: db.calculateFragmentation(),
		LastCompaction:   db.getLastCompaction(),
		FileSize:         fileSize,
		UsedSize:         usedSize,
		TotalPages:       totalPages,
		FreePages:        freePages,
	}
}

// calculateFragmentation calculates a fragmentation index for the database.
// Returns a value between 0.0 (contiguous) and 1.0 (maximally fragmented).
func (db *DB) calculateFragmentation() float64 {
	if db.freelist == nil {
		return 0.0
	}

	// Get count of all free pages (including pending)
	count := db.freelist.count()
	if count <= 1 {
		return 0.0
	}

	// Allocate destination slice and copy all free page IDs
	ids := make([]pgid, count)
	db.freelist.copyall(ids)

	if len(ids) <= 1 {
		return 0.0
	}

	// Count gaps between consecutive free pages
	// More gaps = more fragmentation
	var gaps int
	for i := 1; i < len(ids); i++ {
		if ids[i] != ids[i-1]+1 {
			gaps++
		}
	}

	// Fragmentation is the ratio of gaps to potential gaps
	// Maximum gaps would be len(ids) - 1
	return float64(gaps) / float64(len(ids)-1)
}

// getLastCompaction returns the time of the last compaction.
func (db *DB) getLastCompaction() time.Time {
	db.statlock.RLock()
	defer db.statlock.RUnlock()
	if db.compaction == nil {
		return time.Time{}
	}
	db.compaction.mu.Lock()
	defer db.compaction.mu.Unlock()
	return db.compaction.lastCompaction
}

// setLastCompaction sets the time of the last compaction.
func (db *DB) setLastCompaction(t time.Time) {
	db.statlock.Lock()
	defer db.statlock.Unlock()
	if db.compaction == nil {
		db.compaction = &compactionState{}
	}
	db.compaction.mu.Lock()
	db.compaction.lastCompaction = t
	db.compaction.mu.Unlock()
}

// shouldCompact determines if the database should be compacted based on the options.
func (db *DB) shouldCompact(opts CompactionOptions) bool {
	stats := db.CompactionStats()

	// Check minimum size
	if stats.FileSize < opts.MinSize {
		return false
	}

	// Check free page ratio
	if stats.FreePageRatio < opts.FreePageThreshold {
		return false
	}

	// Check interval
	if !stats.LastCompaction.IsZero() && time.Since(stats.LastCompaction) < opts.MinInterval {
		return false
	}

	return true
}

// StartAutoCompaction starts automatic background compaction.
// Only one auto-compaction routine can run at a time.
func (db *DB) StartAutoCompaction(opts CompactionOptions) error {
	if db.readOnly {
		return ErrDatabaseReadOnly
	}

	db.statlock.Lock()
	if db.compaction == nil {
		db.compaction = &compactionState{}
	}
	db.statlock.Unlock()

	db.compaction.mu.Lock()
	defer db.compaction.mu.Unlock()

	if db.compaction.running {
		return fmt.Errorf("auto-compaction already running")
	}

	ctx, cancel := context.WithCancel(context.Background())
	db.compaction.cancel = cancel
	db.compaction.running = true

	go db.autoCompactionLoop(ctx, opts)

	return nil
}

// StopAutoCompaction stops automatic background compaction.
func (db *DB) StopAutoCompaction() {
	db.statlock.RLock()
	compaction := db.compaction
	db.statlock.RUnlock()

	if compaction == nil {
		return
	}

	compaction.mu.Lock()
	defer compaction.mu.Unlock()

	if compaction.cancel != nil {
		compaction.cancel()
		compaction.cancel = nil
	}
	compaction.running = false
}

// autoCompactionLoop runs the automatic compaction check loop.
func (db *DB) autoCompactionLoop(ctx context.Context, opts CompactionOptions) {
	ticker := time.NewTicker(opts.MinInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if db.shouldCompact(opts) {
				if err := db.Compact(); err != nil {
					// Log error but continue running
					warnf("compaction failed: %v", err)
				}
			}
		}
	}
}

// Compact performs online compaction of the database.
// This creates a new compacted database file and atomically replaces the original.
// Note: This operation requires briefly closing and reopening the database.
func (db *DB) Compact() error {
	if db.readOnly {
		return ErrDatabaseReadOnly
	}

	// Get database path and mode
	db.metalock.Lock()
	if !db.opened {
		db.metalock.Unlock()
		return ErrDatabaseNotOpen
	}
	dbPath := db.path
	db.metalock.Unlock()

	// Create temporary file path
	tmpPath := dbPath + ".compact"

	// Get file permissions from original
	info, err := os.Stat(dbPath)
	if err != nil {
		return fmt.Errorf("stat database file: %w", err)
	}
	mode := info.Mode()

	// Open temporary database
	tmpDB, err := Open(tmpPath, mode, nil)
	if err != nil {
		return fmt.Errorf("open temp database: %w", err)
	}

	// Copy all data to the new database
	err = db.View(func(srcTx *Tx) error {
		return tmpDB.Update(func(dstTx *Tx) error {
			return srcTx.ForEach(func(name []byte, b *Bucket) error {
				dstBucket, err := dstTx.CreateBucket(name)
				if err != nil {
					return fmt.Errorf("create bucket %s: %w", string(name), err)
				}
				if err := copyBucket(b, dstBucket); err != nil {
					return fmt.Errorf("copy bucket %s: %w", string(name), err)
				}
				return nil
			})
		})
	})

	if err != nil {
		tmpDB.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("copy data: %w", err)
	}

	// Close temporary database
	if err := tmpDB.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("close temp database: %w", err)
	}

	// Close original database
	if err := db.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("close original database: %w", err)
	}

	// Atomic swap
	if err := os.Rename(tmpPath, dbPath); err != nil {
		return fmt.Errorf("rename temp to original: %w", err)
	}

	// Reopen database
	newDB, err := Open(dbPath, mode, nil)
	if err != nil {
		return fmt.Errorf("reopen database: %w", err)
	}

	// Copy new DB state to original (shallow copy of public fields)
	db.StrictMode = newDB.StrictMode
	db.NoSync = newDB.NoSync
	db.NoGrowSync = newDB.NoGrowSync
	db.MmapFlags = newDB.MmapFlags
	db.MaxBatchSize = newDB.MaxBatchSize
	db.MaxBatchDelay = newDB.MaxBatchDelay
	db.AllocSize = newDB.AllocSize

	// Copy private fields (this is safe since we just created newDB)
	db.path = newDB.path
	db.file = newDB.file
	db.dataref = newDB.dataref
	db.data = newDB.data
	db.datasz = newDB.datasz
	db.filesz = newDB.filesz
	db.meta0 = newDB.meta0
	db.meta1 = newDB.meta1
	db.pageSize = newDB.pageSize
	db.opened = newDB.opened
	db.freelist = newDB.freelist
	db.pagePool = newDB.pagePool

	// Record compaction time
	db.setLastCompaction(time.Now())

	return nil
}

// copyBucket recursively copies a bucket and all its contents.
func copyBucket(src, dst *Bucket) error {
	// Copy bucket properties
	if err := dst.SetSequence(src.Sequence()); err != nil {
		return err
	}

	// Iterate through all keys
	c := src.Cursor()
	for k, v := c.First(); k != nil; k, v = c.Next() {
		if v == nil {
			// Nested bucket
			srcNested := src.Bucket(k)
			if srcNested == nil {
				continue
			}
			dstNested, err := dst.CreateBucket(k)
			if err != nil {
				return err
			}
			if err := copyBucket(srcNested, dstNested); err != nil {
				return err
			}
		} else {
			// Key-value pair
			if err := dst.Put(k, v); err != nil {
				return err
			}
		}
	}

	return nil
}
