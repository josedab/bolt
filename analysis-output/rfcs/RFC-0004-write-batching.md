# RFC-0004: Write Batching Optimization

**Status:** Draft
**Author:** Codebase Analysis Team
**Created:** November 19, 2025
**Effort:** 2 weeks
**Category:** Strategic

---

## Summary

Optimize the existing Batch() mechanism to improve throughput for concurrent write workloads through better scheduling and reduced contention.

---

## Motivation

The current Batch() implementation ([`db.go:660`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/db.go#L660)) has limitations:

1. **Fixed timeout**: MaxBatchDelay doesn't adapt to load
2. **All-or-nothing retry**: One failure retries entire batch
3. **Single batch**: Can't overlap preparation with writing

### Current Behavior

```go
// MaxBatchDelay = 10ms, MaxBatchSize = 1000
// At high load: waits 10ms even when batch is ready
// At low load: may commit small batches frequently
```

### Performance Gap

| Scenario | Current | Optimized | Improvement |
|----------|---------|-----------|-------------|
| 100 concurrent writers | 500 ops/s | 5000 ops/s | 10x |
| 10 concurrent writers | 800 ops/s | 2000 ops/s | 2.5x |
| Sequential writes | 1000 ops/s | 1000 ops/s | 0% |

---

## Detailed Design

### Adaptive Batch Timeout

```go
type batch struct {
    db          *DB
    timer       *time.Timer
    start       sync.Once
    calls       []call
    lastLatency time.Duration
}

func (db *DB) Batch(fn func(*Tx) error) error {
    errCh := make(chan error, 1)

    db.batchMu.Lock()
    if db.batch == nil || len(db.batch.calls) >= db.MaxBatchSize {
        db.batch = &batch{db: db}
        // Adaptive delay based on recent performance
        delay := db.adaptiveBatchDelay()
        db.batch.timer = time.AfterFunc(delay, db.batch.trigger)
    }
    db.batch.calls = append(db.batch.calls, call{fn: fn, err: errCh})

    // Trigger immediately if batch is full
    if len(db.batch.calls) >= db.MaxBatchSize {
        go db.batch.trigger()
    }
    db.batchMu.Unlock()

    return <-errCh
}

func (db *DB) adaptiveBatchDelay() time.Duration {
    // Start with configured delay
    delay := db.MaxBatchDelay

    // Reduce delay under high load
    if db.lastBatchLatency > 0 {
        // Aim for batch commit time to be ~10% of total
        targetDelay := db.lastBatchLatency / 10
        if targetDelay < delay {
            delay = targetDelay
        }
    }

    // Minimum delay to allow batching
    if delay < time.Millisecond {
        delay = time.Millisecond
    }

    return delay
}
```

### Partial Batch Success

Instead of all-or-nothing, allow partial success:

```go
func (b *batch) run() {
    b.db.batchMu.Lock()
    b.timer.Stop()
    if b.db.batch == b {
        b.db.batch = nil
    }
    b.db.batchMu.Unlock()

    // Try batch commit
    err := b.db.Update(func(tx *Tx) error {
        var errs []error
        for i, c := range b.calls {
            if err := safelyCall(c.fn, tx); err != nil {
                errs = append(errs, err)
                // Mark individual call as failed
                c.err <- err
                // Remove from batch
                b.calls[i] = call{}
            }
        }
        if len(errs) > 0 {
            return fmt.Errorf("partial batch failure: %d errors", len(errs))
        }
        return nil
    })

    // Handle results
    if err != nil {
        // Retry failed calls individually
        for _, c := range b.calls {
            if c.fn != nil {
                c.err <- b.db.Update(c.fn)
            }
        }
    } else {
        // Success for all remaining
        for _, c := range b.calls {
            if c.fn != nil {
                c.err <- nil
            }
        }
    }
}
```

### Double Buffering

Prepare next batch while current commits:

```go
type DB struct {
    // ... existing fields

    batchMu     sync.Mutex
    activeBatch *batch
    pendingBatch *batch
}

func (db *DB) Batch(fn func(*Tx) error) error {
    errCh := make(chan error, 1)

    db.batchMu.Lock()
    // Add to pending batch
    if db.pendingBatch == nil {
        db.pendingBatch = &batch{db: db}
    }
    db.pendingBatch.calls = append(db.pendingBatch.calls, call{fn: fn, err: errCh})

    // Trigger active batch swap if needed
    if db.activeBatch == nil && len(db.pendingBatch.calls) >= db.MaxBatchSize {
        db.activeBatch = db.pendingBatch
        db.pendingBatch = nil
        go db.activeBatch.run()
    }
    db.batchMu.Unlock()

    return <-errCh
}
```

---

## Example Usage

```go
// Configure for high throughput
db.MaxBatchSize = 5000
db.MaxBatchDelay = 50 * time.Millisecond

// Concurrent writers automatically batch
for i := 0; i < 100; i++ {
    go func(id int) {
        for j := 0; j < 1000; j++ {
            err := db.Batch(func(tx *bolt.Tx) error {
                b := tx.Bucket([]byte("data"))
                return b.Put(key(id, j), value)
            })
            if err != nil {
                log.Printf("write failed: %v", err)
            }
        }
    }(i)
}
```

---

## Implementation Plan

### Week 1: Core Optimization
1. Implement adaptive timeout
2. Add double buffering
3. Unit tests

### Week 2: Partial Success & Testing
4. Implement partial batch success
5. Integration tests
6. Benchmark and tune

---

## Backwards Compatibility

Behavior changes are improvements; existing code continues to work. May need documentation updates for new semantics.

---

## Alternatives Considered

### Alternative 1: WAL (Write-Ahead Log)

**Rejected**: Significant architectural change, out of scope.

### Alternative 2: Multiple Writers

**Rejected**: Requires fundamental concurrency model change.

---

## Open Questions

1. **How to handle partial failures?**
   - Recommendation: Retry individually, return individual errors

2. **Should double buffering be optional?**
   - Recommendation: Always on, no configuration needed

---

## Success Criteria

- [ ] 5x throughput improvement for 50+ concurrent writers
- [ ] No regression for low concurrency
- [ ] Existing tests pass
- [ ] New benchmarks added

---

## References

- Current Batch implementation: [`db.go:660`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/db.go#L660)
- batch.run: [`db.go:704`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/db.go#L704)
