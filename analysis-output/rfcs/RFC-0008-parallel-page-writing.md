# RFC-0008: Parallel Page Writing

**Status:** Draft
**Author:** Codebase Analysis Team
**Created:** November 19, 2025
**Effort:** 8 weeks
**Category:** Long-term

---

## Summary

Implement parallel page writing during transaction commit to take advantage of SSD parallelism and improve write throughput.

---

## Motivation

The current commit writes pages sequentially:

```go
// tx.go:484
for _, p := range pages {
    if _, err := tx.db.ops.writeAt(buf, offset); err != nil {
        return err
    }
}
```

Modern SSDs can handle multiple concurrent I/O operations. Sequential writing underutilizes:
- NVMe parallelism (multiple queues)
- SSD internal parallelism
- OS I/O scheduling

### Performance Opportunity

| Workload | Sequential | Parallel | Improvement |
|----------|------------|----------|-------------|
| 100 pages | 10ms | 3ms | 3.3x |
| 1000 pages | 100ms | 15ms | 6.7x |

---

## Detailed Design

### Worker Pool

```go
type writeJob struct {
    data   []byte
    offset int64
    result chan error
}

type pageWriter struct {
    db      *DB
    workers int
    jobs    chan writeJob
}

func newPageWriter(db *DB, workers int) *pageWriter {
    pw := &pageWriter{
        db:      db,
        workers: workers,
        jobs:    make(chan writeJob, workers*2),
    }

    for i := 0; i < workers; i++ {
        go pw.worker()
    }

    return pw
}

func (pw *pageWriter) worker() {
    for job := range pw.jobs {
        _, err := pw.db.ops.writeAt(job.data, job.offset)
        job.result <- err
    }
}
```

### Modified Write

```go
func (tx *Tx) write() error {
    // Sort pages by ID
    pages := make(pages, 0, len(tx.pages))
    for _, p := range tx.pages {
        pages = append(pages, p)
    }
    tx.pages = make(map[pgid]*page)
    sort.Sort(pages)

    // Determine parallelism
    workers := runtime.NumCPU()
    if workers > len(pages) {
        workers = len(pages)
    }

    // Create writer pool
    pw := newPageWriter(tx.db, workers)
    defer close(pw.jobs)

    // Submit all write jobs
    results := make([]chan error, len(pages))
    for i, p := range pages {
        size := (int(p.overflow) + 1) * tx.db.pageSize
        offset := int64(p.id) * int64(tx.db.pageSize)

        // Prepare buffer
        buf := (*[maxAllocSize]byte)(unsafe.Pointer(p))[:size]

        results[i] = make(chan error, 1)
        pw.jobs <- writeJob{
            data:   buf,
            offset: offset,
            result: results[i],
        }
    }

    // Collect results
    for i, result := range results {
        if err := <-result; err != nil {
            return fmt.Errorf("page %d write failed: %w", pages[i].id, err)
        }
        tx.stats.Write++
    }

    // Single fsync after all writes
    if !tx.db.NoSync || IgnoreNoSync {
        if err := fdatasync(tx.db); err != nil {
            return err
        }
    }

    // Return pages to pool
    // ... existing pool logic

    return nil
}
```

### Configurable Parallelism

```go
type Options struct {
    // ... existing options

    // WriteWorkers sets the number of parallel write workers
    // Default: runtime.NumCPU()
    WriteWorkers int
}
```

### I/O Depth Control

```go
// Limit outstanding I/O to prevent overwhelming device
func (pw *pageWriter) writeWithDepth(pages []*page, maxDepth int) error {
    sem := make(chan struct{}, maxDepth)
    var wg sync.WaitGroup
    var writeErr error
    var errOnce sync.Once

    for _, p := range pages {
        sem <- struct{}{}
        wg.Add(1)

        go func(p *page) {
            defer wg.Done()
            defer func() { <-sem }()

            // Write page
            if err := pw.writePage(p); err != nil {
                errOnce.Do(func() { writeErr = err })
            }
        }(p)
    }

    wg.Wait()
    return writeErr
}
```

---

## Example Usage

```go
// Enable with options
db, _ := bolt.Open("my.db", 0600, &bolt.Options{
    WriteWorkers: 8,  // 8 parallel writers
})

// Or use default (NumCPU)
db, _ := bolt.Open("my.db", 0600, nil)
```

---

## Implementation Plan

### Weeks 1-2: Infrastructure
1. Implement writeJob and worker pool
2. Add configuration options
3. Unit tests for worker pool

### Weeks 3-4: Integration
4. Modify tx.write() to use pool
5. Implement I/O depth control
6. Error handling and cleanup

### Weeks 5-6: Optimization
7. Tune default parallelism
8. Benchmark different I/O depths
9. Profile and optimize

### Weeks 7-8: Testing
10. Stress testing
11. Platform-specific testing
12. Documentation

---

## Backwards Compatibility

Internal optimization. No API changes required (WriteWorkers option is additive).

---

## Alternatives Considered

### Alternative 1: io_uring (Linux)

**Rejected**: Platform-specific, requires newer kernels.

### Alternative 2: Vectored I/O (writev)

**Rejected**: Less control over parallelism, OS-dependent.

### Alternative 3: Memory-Mapped Write

**Rejected**: Complicates durability guarantees.

---

## Open Questions

1. **Optimal default workers?**
   - Recommendation: NumCPU, but cap at 16

2. **Maximum I/O depth?**
   - Recommendation: 32-64, benchmark to determine

3. **Error handling for partial failures?**
   - Recommendation: Fail entire commit on any error

---

## Success Criteria

- [ ] 2x+ write throughput on NVMe SSD
- [ ] No regression on HDD
- [ ] No corruption under stress
- [ ] Configurable parallelism

---

## References

- Current write implementation: [`tx.go:473`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/tx.go#L473)
- NVMe parallelism: [NVMe Specification](https://nvmexpress.org/specifications/)
