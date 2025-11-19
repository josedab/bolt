# RFC-0005: Automatic Compaction Scheduling

**Status:** Draft
**Author:** Codebase Analysis Team
**Created:** November 19, 2025
**Effort:** 2 weeks
**Category:** Strategic

---

## Summary

Implement automatic database compaction scheduling to maintain optimal performance without manual intervention.

---

## Motivation

Bolt databases grow but don't automatically shrink. Deleted pages go to the freelist but the file doesn't compact. Over time:

1. **File bloat**: Database file larger than necessary
2. **Fragmentation**: Free pages scattered throughout file
3. **Performance degradation**: More pages to skip during iteration

### Current State

Manual compaction required:

```bash
bolt compact -o new.db old.db
mv new.db old.db
```

This requires:
- Downtime (must close database)
- Manual monitoring
- Operational overhead

---

## Detailed Design

### Compaction Metrics

```go
type CompactionStats struct {
    FreePageRatio    float64   // Free pages / total pages
    FragmentationIdx float64   // Measure of page scatter
    LastCompaction   time.Time
    FileSize         int64
    UsedSize         int64
}

func (db *DB) CompactionStats() CompactionStats {
    stats := db.Stats()
    totalPages := db.meta().pgid
    freePages := pgid(stats.FreePageN + stats.PendingPageN)

    return CompactionStats{
        FreePageRatio:    float64(freePages) / float64(totalPages),
        FragmentationIdx: db.calculateFragmentation(),
        LastCompaction:   db.lastCompaction,
        FileSize:         db.filesz,
        UsedSize:         int64(totalPages-freePages) * int64(db.pageSize),
    }
}
```

### Compaction Triggers

```go
type CompactionOptions struct {
    // Trigger compaction when free pages exceed this ratio
    FreePageThreshold float64 // Default: 0.5 (50%)

    // Minimum interval between compactions
    MinInterval time.Duration // Default: 1 hour

    // Minimum database size to consider compaction
    MinSize int64 // Default: 10 MB

    // Whether to run compaction automatically
    AutoCompact bool // Default: false
}
```

### Background Compaction

```go
func (db *DB) StartAutoCompaction(opts CompactionOptions) {
    go func() {
        ticker := time.NewTicker(opts.MinInterval)
        defer ticker.Stop()

        for range ticker.C {
            if db.shouldCompact(opts) {
                if err := db.Compact(); err != nil {
                    log.Printf("compaction failed: %v", err)
                }
            }
        }
    }()
}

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
    if time.Since(stats.LastCompaction) < opts.MinInterval {
        return false
    }

    return true
}
```

### Online Compaction

```go
func (db *DB) Compact() error {
    // Create temporary file
    tmpPath := db.path + ".compact"
    tmpDB, err := Open(tmpPath, 0600, nil)
    if err != nil {
        return err
    }

    // Copy all data
    err = db.View(func(srcTx *bolt.Tx) error {
        return tmpDB.Update(func(dstTx *bolt.Tx) error {
            return srcTx.ForEach(func(name []byte, b *bolt.Bucket) error {
                dstBucket, err := dstTx.CreateBucket(name)
                if err != nil {
                    return err
                }
                return copyBucket(b, dstBucket)
            })
        })
    })

    if err != nil {
        tmpDB.Close()
        os.Remove(tmpPath)
        return err
    }

    tmpDB.Close()

    // Atomic swap (requires closing and reopening)
    db.Close()

    if err := os.Rename(tmpPath, db.path); err != nil {
        return err
    }

    // Reopen
    newDB, err := Open(db.path, 0600, nil)
    if err != nil {
        return err
    }

    *db = *newDB
    db.lastCompaction = time.Now()

    return nil
}
```

---

## Example Usage

```go
// Enable automatic compaction
db, _ := bolt.Open("my.db", 0600, nil)

db.StartAutoCompaction(bolt.CompactionOptions{
    FreePageThreshold: 0.3,      // Compact when 30% free
    MinInterval:       time.Hour,
    MinSize:           10 << 20, // 10 MB minimum
    AutoCompact:       true,
})

// Or manual compaction
if stats := db.CompactionStats(); stats.FreePageRatio > 0.5 {
    db.Compact()
}
```

---

## Implementation Plan

### Week 1: Metrics and Detection
1. Implement CompactionStats
2. Add fragmentation calculation
3. Implement trigger logic

### Week 2: Compaction and Scheduling
4. Implement online Compact()
5. Add background scheduler
6. Testing and documentation

---

## Backwards Compatibility

New optional functionality. Fully backwards compatible.

---

## Alternatives Considered

### Alternative 1: Incremental Compaction

**Rejected**: Would require significant changes to page management.

### Alternative 2: Compaction During Commit

**Rejected**: Would increase commit latency.

---

## Open Questions

1. **How to handle compaction during high load?**
   - Recommendation: Pause writes briefly during final swap

2. **Should compaction be cancellable?**
   - Recommendation: Yes, via context

---

## Success Criteria

- [ ] Automatic compaction maintains <30% free pages
- [ ] No data loss during compaction
- [ ] Minimal impact on read/write operations
- [ ] Clear metrics for monitoring

---

## References

- CLI compact command: [`cmd/bolt/main.go`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/cmd/bolt/main.go)
- Freelist stats: [`db.go:929`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/db.go#L929)
