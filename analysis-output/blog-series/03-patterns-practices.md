# Patterns and Best Practices in Bolt

**Series:** Understanding Bolt
**Post:** 3 of 6
**Reading Time:** 12 minutes
**Commit SHA:** [fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5](https://github.com/boltdb/bolt/tree/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5)

---

## What You'll Learn

- Idiomatic patterns for working with Bolt
- Error handling and transaction strategies
- Common anti-patterns to avoid
- Testing approaches used in the codebase

---

## Introduction

Bolt's API is intentionally small, but its simplicity means that *how* you use it matters. In this post, we'll explore patterns—both from the Bolt codebase itself and from production usage—that lead to robust, efficient applications.

---

## Transaction Patterns

### Pattern 1: Managed Transactions

Always prefer `View()` and `Update()` over manual `Begin()`/`Commit()`/`Rollback()`:

```go
// Good: Managed transaction
err := db.Update(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    return bucket.Put([]byte("key"), []byte("value"))
})

// Avoid: Manual transaction management
tx, err := db.Begin(true)
if err != nil {
    return err
}
bucket := tx.Bucket([]byte("users"))
if err := bucket.Put([]byte("key"), []byte("value")); err != nil {
    tx.Rollback()  // Easy to forget!
    return err
}
return tx.Commit()
```

Why? Managed transactions automatically rollback on error or panic. The implementation shows this ([`db.go:581`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/db.go#L581)):

```go
func (db *DB) Update(fn func(*Tx) error) error {
    t, err := db.Begin(true)
    if err != nil {
        return err
    }

    // Rollback on panic
    defer func() {
        if t.db != nil {
            t.rollback()
        }
    }()

    t.managed = true
    err = fn(t)
    t.managed = false
    if err != nil {
        _ = t.Rollback()
        return err
    }

    return t.Commit()
}
```

### Pattern 2: Batch Writes for Concurrency

When multiple goroutines need to write, use `Batch()`:

```go
// Good: Batch combines concurrent writes
for i := 0; i < 10; i++ {
    go func(id int) {
        err := db.Batch(func(tx *bolt.Tx) error {
            bucket := tx.Bucket([]byte("counters"))
            key := []byte(fmt.Sprintf("counter_%d", id))
            return bucket.Put(key, []byte("1"))
        })
        if err != nil {
            log.Printf("batch error: %v", err)
        }
    }(i)
}
```

The batch mechanism ([`db.go:660`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/db.go#L660)) combines multiple calls into single transactions:

```go
func (db *DB) Batch(fn func(*Tx) error) error {
    // Add to current batch or create new one
    db.batchMu.Lock()
    if db.batch == nil || len(db.batch.calls) >= db.MaxBatchSize {
        db.batch = &batch{db: db}
        db.batch.timer = time.AfterFunc(db.MaxBatchDelay, db.batch.trigger)
    }
    db.batch.calls = append(db.batch.calls, call{fn: fn, err: errCh})
    db.batchMu.Unlock()

    // Wait for result
    return <-errCh
}
```

**Important**: Your batch function may be called multiple times if the batch fails. Make it idempotent!

### Pattern 3: Read-Only for Reads

Always use `View()` for read-only operations:

```go
// Good: Read-only transaction
var email string
err := db.View(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    email = string(bucket.Get([]byte("john")))
    return nil
})

// Bad: Using Update() for reads
err := db.Update(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    email = string(bucket.Get([]byte("john")))
    return nil
})
```

Read-only transactions:
- Can run concurrently (no serialization)
- Don't acquire the write lock
- Don't allocate dirty pages

---

## Error Handling Patterns

### Pattern 4: Sentinel Errors

Bolt uses sentinel errors for comparison ([`errors.go`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/errors.go)):

```go
err := db.Update(func(tx *bolt.Tx) error {
    _, err := tx.CreateBucket([]byte("users"))
    return err
})

// Check for specific error
if err == bolt.ErrBucketExists {
    // Bucket already exists, that's okay
    log.Println("bucket already exists")
} else if err != nil {
    return err
}
```

Common errors to handle:
- `ErrBucketExists` / `ErrBucketNotFound`
- `ErrKeyTooLarge` / `ErrValueTooLarge`
- `ErrTxClosed` / `ErrTxNotWritable`

### Pattern 5: Return Early from Transactions

Return errors immediately to trigger rollback:

```go
err := db.Update(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    if bucket == nil {
        return fmt.Errorf("bucket not found")  // Triggers rollback
    }

    value := bucket.Get([]byte("john"))
    if value == nil {
        return fmt.Errorf("user not found")  // Triggers rollback
    }

    // Continue with operation
    return bucket.Put([]byte("john_backup"), value)
})
```

---

## Bucket Organization Patterns

### Pattern 6: Flat vs. Nested Buckets

Choose based on access patterns:

**Flat buckets** (better for cross-cutting queries):
```go
// All users in one bucket
users/
  user:1 → {name: "alice", role: "admin"}
  user:2 → {name: "bob", role: "user"}
```

**Nested buckets** (better for hierarchical data):
```go
// Users organized by role
users/
  admins/
    alice → {email: "..."}
  users/
    bob → {email: "..."}
```

### Pattern 7: Key Design

Keys are sorted lexicographically, so design them carefully:

```go
// Good: Sortable timestamp keys
key := fmt.Sprintf("%020d_%s", time.Now().UnixNano(), id)

// Bad: Non-sortable
key := fmt.Sprintf("%s_%d", id, time.Now().Unix())
```

For numeric ordering, use fixed-width formatting or binary encoding:

```go
// Binary encoding for numeric keys
key := make([]byte, 8)
binary.BigEndian.PutUint64(key, uint64(timestamp))
```

### Pattern 8: CreateBucketIfNotExists

Avoid the create-then-check pattern:

```go
// Good: Atomic create-if-not-exists
err := db.Update(func(tx *bolt.Tx) error {
    bucket, err := tx.CreateBucketIfNotExists([]byte("users"))
    if err != nil {
        return err
    }
    return bucket.Put([]byte("key"), []byte("value"))
})

// Avoid: Race-prone check-then-create
err := db.Update(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    if bucket == nil {
        bucket, _ = tx.CreateBucket([]byte("users"))
    }
    // ...
})
```

---

## Memory and Performance Patterns

### Pattern 9: Copy Values Out of Transactions

Values are only valid during the transaction:

```go
// Good: Copy value
var email []byte
err := db.View(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    value := bucket.Get([]byte("john"))

    // Copy because value references mmap
    email = make([]byte, len(value))
    copy(email, value)
    return nil
})
// Safe to use email here

// Bad: Use value after transaction
var email []byte
err := db.View(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    email = bucket.Get([]byte("john"))  // Direct mmap reference
    return nil
})
// DANGER: email may point to remapped memory
```

### Pattern 10: Iterate with Cursor

For large iterations, prefer cursor over `ForEach`:

```go
// Good: Cursor allows early exit
err := db.View(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("logs"))
    cursor := bucket.Cursor()

    count := 0
    for k, v := cursor.First(); k != nil && count < 100; k, v = cursor.Next() {
        process(k, v)
        count++
    }
    return nil
})

// ForEach can't exit early
err := db.View(func(tx *bolt.Tx) error {
    count := 0
    return bucket.ForEach(func(k, v []byte) error {
        if count >= 100 {
            return nil  // Can't stop iteration!
        }
        process(k, v)
        count++
        return nil
    })
})
```

### Pattern 11: Batch Multiple Writes

Group writes in single transactions:

```go
// Good: Single transaction for multiple writes
err := db.Update(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    for _, user := range users {
        if err := bucket.Put(user.ID, user.Data); err != nil {
            return err
        }
    }
    return nil
})

// Bad: Transaction per write
for _, user := range users {
    err := db.Update(func(tx *bolt.Tx) error {
        bucket := tx.Bucket([]byte("users"))
        return bucket.Put(user.ID, user.Data)
    })
    if err != nil {
        return err
    }
}
```

Each transaction has overhead: locking, spilling nodes, fsync.

---

## Testing Patterns

### Pattern 12: Test with Temporary Database

Bolt's tests create temporary files ([`db_test.go`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/db_test.go)):

```go
func TestMyFeature(t *testing.T) {
    // Create temporary file
    f, err := ioutil.TempFile("", "bolt-test-")
    if err != nil {
        t.Fatal(err)
    }
    path := f.Name()
    f.Close()
    defer os.Remove(path)

    // Open database
    db, err := bolt.Open(path, 0600, nil)
    if err != nil {
        t.Fatal(err)
    }
    defer db.Close()

    // Run tests
    // ...
}
```

### Pattern 13: Test Helper Functions

Extract common test setup:

```go
func withTestDB(t *testing.T, fn func(*bolt.DB)) {
    t.Helper()

    f, _ := ioutil.TempFile("", "bolt-")
    path := f.Name()
    f.Close()
    defer os.Remove(path)

    db, err := bolt.Open(path, 0600, nil)
    if err != nil {
        t.Fatal(err)
    }
    defer db.Close()

    fn(db)
}

func TestExample(t *testing.T) {
    withTestDB(t, func(db *bolt.DB) {
        // Test code
    })
}
```

### Pattern 14: Property-Based Testing

Bolt uses `testing/quick` for randomized tests ([`quick_test.go`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/quick_test.go)):

```go
func TestBucket_Put_Quick(t *testing.T) {
    f := func(keys [][]byte, values [][]byte) bool {
        // Property: all written values can be read back
        // ...
    }
    quick.Check(f, nil)
}
```

---

## Anti-Patterns to Avoid

### Anti-Pattern 1: Long-Running Read Transactions

```go
// Bad: Holds transaction while waiting
err := db.View(func(tx *bolt.Tx) error {
    value := tx.Bucket([]byte("b")).Get([]byte("k"))

    // This blocks page reclamation!
    result := callSlowExternalService(value)

    return nil
})

// Good: Copy and release transaction
var value []byte
err := db.View(func(tx *bolt.Tx) error {
    v := tx.Bucket([]byte("b")).Get([]byte("k"))
    value = make([]byte, len(v))
    copy(value, v)
    return nil
})
result := callSlowExternalService(value)
```

Long read transactions prevent page reclamation, causing database growth.

### Anti-Pattern 2: Read-Write Transactions in Same Goroutine

```go
// Deadlock risk!
err := db.View(func(tx *bolt.Tx) error {
    // This blocks waiting for View to release mmap lock
    err := db.Update(func(tx *bolt.Tx) error {
        return nil
    })
    return err
})
```

### Anti-Pattern 3: Ignoring Errors

```go
// Bad: Ignoring error from Put
db.Update(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    bucket.Put([]byte("key"), largeValue)  // Error ignored!
    return nil
})

// Good: Check errors
db.Update(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    if err := bucket.Put([]byte("key"), largeValue); err != nil {
        return err  // Triggers rollback
    }
    return nil
})
```

---

## Design Patterns in Bolt's Codebase

### Functional Options Pattern

Bolt uses optional configuration:

```go
// Options struct with defaults
db, err := bolt.Open("my.db", 0600, &bolt.Options{
    Timeout:         1 * time.Second,
    ReadOnly:        true,
    InitialMmapSize: 10 * 1024 * 1024,
})
```

### Statistics Aggregation

Bolt aggregates statistics across transactions:

```go
// TxStats are added to DB stats on transaction close
func (tx *Tx) close() {
    db.stats.TxStats.add(&tx.stats)
}
```

### Page Pooling

Bolt reuses page buffers to reduce allocations:

```go
// db.go:222
db.pagePool = sync.Pool{
    New: func() interface{} {
        return make([]byte, db.pageSize)
    },
}
```

---

## Key Takeaways

1. **Use managed transactions**: `View()` and `Update()` handle rollback
2. **Copy values out**: They're only valid during the transaction
3. **Batch writes**: Multiple keys in one transaction
4. **Handle sentinel errors**: Check for specific error conditions
5. **Design keys carefully**: Lexicographic ordering matters
6. **Avoid long read transactions**: They prevent page reclamation
7. **Test with temporary databases**: Clean isolation per test

---

*Next: Extending and Integrating Bolt →*
