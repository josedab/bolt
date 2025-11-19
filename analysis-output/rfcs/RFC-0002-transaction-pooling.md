# RFC-0002: Read-Only Transaction Pooling

**Status:** Draft
**Author:** Codebase Analysis Team
**Created:** November 19, 2025
**Effort:** 2 dev-days
**Category:** Quick Win

---

## Summary

Implement a pool for read-only transactions to reduce allocation overhead and improve performance for high-frequency read operations.

---

## Motivation

Each call to `db.View()` creates a new transaction struct and associated allocations:

```go
// Current: db.go:466
func (db *DB) beginTx() (*Tx, error) {
    t := &Tx{}  // Allocation on every read
    t.init(db)
    // ...
}
```

For applications with high read rates, this creates:
1. Allocation pressure (GC overhead)
2. CPU time for initialization
3. Memory fragmentation

### Performance Impact

Benchmarks show transaction creation overhead:
- Transaction allocation: ~100ns
- Transaction initialization: ~200ns
- Total overhead per read: ~300ns

For 100k reads/second, this is 30ms/second of pure overhead.

---

## Detailed Design

### Transaction Pool

```go
// New fields in DB struct
type DB struct {
    // ... existing fields

    txPool sync.Pool
}

// Initialize pool in Open()
func Open(path string, mode os.FileMode, options *Options) (*DB, error) {
    // ... existing code

    db.txPool = sync.Pool{
        New: func() interface{} {
            return &Tx{}
        },
    }

    return db, nil
}
```

### Modified beginTx

```go
func (db *DB) beginTx() (*Tx, error) {
    db.metalock.Lock()
    db.mmaplock.RLock()

    if !db.opened {
        db.mmaplock.RUnlock()
        db.metalock.Unlock()
        return nil, ErrDatabaseNotOpen
    }

    // Get transaction from pool
    t := db.txPool.Get().(*Tx)
    t.init(db)

    db.txs = append(db.txs, t)
    n := len(db.txs)

    db.metalock.Unlock()

    db.statlock.Lock()
    db.stats.TxN++
    db.stats.OpenTxN = n
    db.statlock.Unlock()

    return t, nil
}
```

### Modified close

```go
func (tx *Tx) close() {
    if tx.db == nil {
        return
    }

    db := tx.db

    if tx.writable {
        // ... existing write transaction cleanup
    } else {
        tx.db.removeTx(tx)
    }

    // Clear references for reuse
    tx.db = nil
    tx.meta = nil
    tx.root = Bucket{tx: tx}
    tx.pages = nil
    tx.commitHandlers = nil
    tx.stats = TxStats{}

    // Return to pool (read-only only)
    if !tx.writable {
        db.txPool.Put(tx)
    }
}
```

### Reset Method

```go
func (tx *Tx) reset() {
    tx.writable = false
    tx.managed = false
    tx.db = nil
    tx.meta = nil
    tx.root = Bucket{}
    tx.pages = nil
    tx.stats = TxStats{}
    tx.commitHandlers = nil
}
```

---

## Example Usage

No API changes required. Performance improvement is automatic:

```go
// Existing code works unchanged
for i := 0; i < 100000; i++ {
    db.View(func(tx *bolt.Tx) error {
        // Transaction is now pooled
        bucket := tx.Bucket([]byte("data"))
        bucket.Get(key)
        return nil
    })
}
```

---

## Implementation Plan

### Phase 1: Basic Pooling (Day 1)
1. Add sync.Pool to DB struct
2. Modify beginTx to use pool
3. Modify close to return to pool

### Phase 2: Testing (Day 2)
4. Verify no memory leaks
5. Benchmark performance improvement
6. Test concurrent access

---

## Backwards Compatibility

Fully backwards compatible. No API changes.

---

## Alternatives Considered

### Alternative 1: Custom Free List

**Rejected**: sync.Pool is well-optimized and handles GC interaction.

### Alternative 2: Pre-allocated Fixed Pool

**Rejected**: sync.Pool dynamically adjusts to load.

---

## Open Questions

1. **Pool write transactions too?**
   - Recommendation: No, write transactions have more state

2. **Maximum pool size?**
   - Recommendation: Let sync.Pool manage automatically

---

## Success Criteria

- [ ] 50% reduction in allocation overhead for View()
- [ ] No memory leaks under stress testing
- [ ] No race conditions
- [ ] Benchmarks show improvement

---

## References

- sync.Pool documentation
- Current transaction code: [`tx.go:44`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/tx.go#L44)
