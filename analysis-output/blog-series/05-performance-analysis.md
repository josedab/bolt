# Performance Analysis and Optimization

**Series:** Understanding Bolt
**Post:** 5 of 6
**Reading Time:** 13 minutes
**Commit SHA:** [fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5](https://github.com/boltdb/bolt/tree/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5)

---

## What You'll Learn

- Bolt's performance characteristics and sweet spots
- Benchmarking methodology
- Optimization techniques for different workloads
- Monitoring and troubleshooting strategies

---

## Introduction

Bolt's performance profile is shaped by its design: memory-mapped files for reads, single-threaded writes with fsync. Understanding these fundamentals helps you predict performance and optimize for your specific workload.

---

## Performance Characteristics

### Read Performance

Bolt excels at reads due to memory mapping:

```
┌─────────────┐     ┌─────────────┐     ┌─────────────┐
│ Application │ ──> │   Mmap      │ ──> │ OS Page     │
│ bucket.Get()│     │ (zero-copy) │     │ Cache       │
└─────────────┘     └─────────────┘     └─────────────┘
```

**Typical Read Latency:**
- Hot data (in page cache): ~1-5 μs
- Cold data (disk read): ~100-500 μs (SSD), ~5-10 ms (HDD)

**Why it's fast:**
1. No data copying from kernel to userspace
2. Binary search in B+tree: O(log n)
3. Sequential page access for range scans

### Write Performance

Writes are slower due to safety requirements:

```
┌─────────────┐     ┌─────────────┐     ┌─────────────┐
│ bucket.Put()│ ──> │ Modify      │ ──> │ Commit      │
│             │     │ Nodes       │     │ (fsync)     │
└─────────────┘     └─────────────┘     └─────────────┘
```

**Typical Write Latency:**
- Single key: ~1-5 ms (with fsync)
- Batch of 1000 keys: ~10-50 ms

**Why it's slower:**
1. Single writer lock serializes all writes
2. Copy-on-write allocates new pages
3. fsync waits for disk persistence

---

## Benchmarking Methodology

### CLI Benchmarks

Bolt includes a benchmark command:

```bash
bolt bench -count 10000 -batch-size 1000 my.db
```

### Custom Benchmarks

```go
func BenchmarkGet(b *testing.B) {
    // Setup
    db := setupTestDB(b)
    defer db.Close()

    // Populate data
    db.Update(func(tx *bolt.Tx) error {
        bucket, _ := tx.CreateBucket([]byte("bench"))
        for i := 0; i < 10000; i++ {
            bucket.Put(itob(uint64(i)), make([]byte, 100))
        }
        return nil
    })

    // Benchmark
    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        db.View(func(tx *bolt.Tx) error {
            bucket := tx.Bucket([]byte("bench"))
            bucket.Get(itob(uint64(i % 10000)))
            return nil
        })
    }
}

func BenchmarkPut(b *testing.B) {
    db := setupTestDB(b)
    defer db.Close()

    db.Update(func(tx *bolt.Tx) error {
        tx.CreateBucket([]byte("bench"))
        return nil
    })

    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        db.Update(func(tx *bolt.Tx) error {
            bucket := tx.Bucket([]byte("bench"))
            return bucket.Put(itob(uint64(i)), make([]byte, 100))
        })
    }
}
```

### Profiling

```bash
go test -cpuprofile cpu.prof -memprofile mem.prof -bench .
go tool pprof cpu.prof
```

---

## Read Optimization

### 1. Avoid Unnecessary Transactions

Each View() has overhead:

```go
// Bad: Transaction per read
for _, id := range ids {
    db.View(func(tx *bolt.Tx) error {
        bucket.Get(itob(id))
        return nil
    })
}

// Good: Batch reads in one transaction
db.View(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    for _, id := range ids {
        bucket.Get(itob(id))
    }
    return nil
})
```

### 2. Use Cursor for Range Scans

```go
// Good: Cursor iteration
db.View(func(tx *bolt.Tx) error {
    c := tx.Bucket([]byte("logs")).Cursor()
    for k, v := c.Seek(startKey); k != nil && bytes.Compare(k, endKey) <= 0; k, v = c.Next() {
        process(k, v)
    }
    return nil
})
```

### 3. Pre-allocate Mmap Size

For large databases, pre-allocate to avoid remapping:

```go
db, _ := bolt.Open("large.db", 0600, &bolt.Options{
    InitialMmapSize: 1 << 30, // 1 GB
})
```

This prevents blocking write transactions during mmap growth.

### 4. Use O_DIRECT for Large Backups

When backing up databases larger than RAM:

```go
tx.WriteFlag = syscall.O_DIRECT
tx.WriteTo(writer)
```

This bypasses the page cache, avoiding cache pollution.

---

## Write Optimization

### 1. Batch Writes

The most important optimization. Each transaction has ~1ms overhead from fsync:

```go
// Bad: 1000 transactions = ~1000ms
for i := 0; i < 1000; i++ {
    db.Update(func(tx *bolt.Tx) error {
        return tx.Bucket([]byte("b")).Put(key, value)
    })
}

// Good: 1 transaction = ~5ms
db.Update(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("b"))
    for i := 0; i < 1000; i++ {
        bucket.Put(key, value)
    }
    return nil
})
```

### 2. Use Batch() for Concurrent Writers

```go
// Automatically batches concurrent calls
for i := 0; i < 100; i++ {
    go func(id int) {
        db.Batch(func(tx *bolt.Tx) error {
            return tx.Bucket([]byte("b")).Put(itob(uint64(id)), data)
        })
    }(i)
}
```

Configure batch parameters:

```go
db.MaxBatchSize = 10000        // Items per batch
db.MaxBatchDelay = 50 * time.Millisecond
```

### 3. Tune Fill Percent for Workload

```go
db.Update(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("sequential"))

    // High fill for append-only workloads
    bucket.FillPercent = 0.9

    // Lower fill for random inserts (default 0.5)
    bucket.FillPercent = 0.5

    return nil
})
```

Higher fill = smaller files, more splits on insert
Lower fill = larger files, fewer splits

### 4. Disable Sync for Bulk Loading

**WARNING: Only for initial bulk loading where you can rebuild from source!**

```go
db.NoSync = true

// Bulk load
for batch := range batches {
    db.Update(func(tx *bolt.Tx) error {
        // ... load data
        return nil
    })
}

// Re-enable and sync
db.NoSync = false
db.Sync()
```

### 5. Pre-create Buckets

Create buckets at startup, not during writes:

```go
func initDB(db *bolt.DB) error {
    return db.Update(func(tx *bolt.Tx) error {
        buckets := []string{"users", "posts", "comments", "sessions"}
        for _, name := range buckets {
            if _, err := tx.CreateBucketIfNotExists([]byte(name)); err != nil {
                return err
            }
        }
        return nil
    })
}
```

---

## Memory Optimization

### 1. Close Read Transactions Promptly

Long-running read transactions prevent page reclamation:

```go
// Bad: Transaction spans slow operation
db.View(func(tx *bolt.Tx) error {
    data := tx.Bucket([]byte("b")).Get(key)
    slowProcess(data)  // Holds transaction open!
    return nil
})

// Good: Copy data and release transaction
var data []byte
db.View(func(tx *bolt.Tx) error {
    v := tx.Bucket([]byte("b")).Get(key)
    data = make([]byte, len(v))
    copy(data, v)
    return nil
})
slowProcess(data)
```

### 2. Monitor Open Transactions

```go
stats := db.Stats()
if stats.OpenTxN > 10 {
    log.Warn("many open read transactions", "count", stats.OpenTxN)
}
```

### 3. Compact Periodically

Free pages from deleted data don't shrink the file:

```go
// Check fragmentation
stats := db.Stats()
fragmentation := float64(stats.FreePageN) / float64(totalPages)

if fragmentation > 0.5 {
    // More than 50% free space, consider compaction
    compactDatabase(oldPath, newPath)
}
```

---

## Storage Optimization

### 1. Compress Values

Bolt doesn't compress data. For large values:

```go
import "compress/gzip"

func compressedPut(bucket *bolt.Bucket, key, value []byte) error {
    var buf bytes.Buffer
    gz := gzip.NewWriter(&buf)
    gz.Write(value)
    gz.Close()
    return bucket.Put(key, buf.Bytes())
}

func compressedGet(bucket *bolt.Bucket, key []byte) ([]byte, error) {
    data := bucket.Get(key)
    gz, _ := gzip.NewReader(bytes.NewReader(data))
    return ioutil.ReadAll(gz)
}
```

### 2. Use Efficient Serialization

```go
// JSON: ~200 bytes, slow
data, _ := json.Marshal(user)

// Protocol Buffers: ~80 bytes, fast
data, _ := proto.Marshal(user)

// Custom binary: ~50 bytes, fastest
data := make([]byte, 50)
binary.BigEndian.PutUint64(data[0:8], user.ID)
copy(data[8:], user.Name)
```

### 3. Minimize Key Size

Keys are stored in both branch and leaf nodes:

```go
// Bad: Long string keys
"user:john.doe@example.com:profile:settings"

// Good: Binary ID keys
uint64 → 8 bytes
```

---

## Monitoring

### Key Metrics to Track

```go
type BoltMetrics struct {
    FreePages      int
    PendingPages   int
    TotalTx        int
    OpenTx         int
    PageAllocs     int
    PageWrites     int
    WriteTime      time.Duration
    RebalanceTime  time.Duration
    SpillTime      time.Duration
}

func collectMetrics(db *bolt.DB) BoltMetrics {
    stats := db.Stats()
    return BoltMetrics{
        FreePages:     stats.FreePageN,
        PendingPages:  stats.PendingPageN,
        TotalTx:       stats.TxN,
        OpenTx:        stats.OpenTxN,
        PageAllocs:    stats.TxStats.PageCount,
        PageWrites:    stats.TxStats.Write,
        WriteTime:     stats.TxStats.WriteTime,
        RebalanceTime: stats.TxStats.RebalanceTime,
        SpillTime:     stats.TxStats.SpillTime,
    }
}
```

### Warning Signs

| Metric | Warning | Cause |
|--------|---------|-------|
| OpenTxN > 100 | Many open readers | Slow consumers or leaks |
| FreePageN > 50% | High fragmentation | Need compaction |
| WriteTime increasing | Disk slowdown | I/O bottleneck |
| PendingPageN growing | Page accumulation | Long-running readers |

---

## Scaling Strategies

### When Bolt Isn't Enough

Signs you've outgrown Bolt:
- Write throughput > 10k ops/sec needed
- Database > 100 GB
- Need distributed access
- Complex queries required

### Horizontal Scaling

Shard by key:

```go
type ShardedDB struct {
    shards []*bolt.DB
}

func (s *ShardedDB) Get(key []byte) ([]byte, error) {
    shard := s.shards[hash(key) % len(s.shards)]
    // ... get from shard
}
```

### Vertical Scaling

- **More RAM**: Larger page cache
- **Fast SSD**: Lower fsync latency
- **More CPU cores**: Doesn't help (single writer)

### Migration Path

When you outgrow Bolt:
1. **bbolt**: Active fork with improvements
2. **BadgerDB**: LSM-based, better write throughput
3. **CockroachDB/TiKV**: Distributed, SQL support

---

## Performance Checklist

### Before Going to Production

- [ ] Batch writes (aim for 100-1000 keys per transaction)
- [ ] Use Cursor for iterations (not ForEach)
- [ ] Copy values out of transactions
- [ ] Pre-allocate InitialMmapSize for large DBs
- [ ] Set appropriate FillPercent
- [ ] Create buckets at startup
- [ ] Monitor OpenTxN and FreePageN
- [ ] Plan for compaction schedule

### If Performance Degrades

1. Check OpenTxN (transaction leaks?)
2. Check FreePageN (need compaction?)
3. Profile with pprof
4. Check disk I/O with iostat
5. Verify batch sizes

---

## Key Takeaways

1. **Reads are fast**: Zero-copy from mmap
2. **Writes have overhead**: fsync dominates latency
3. **Batch aggressively**: Single most important optimization
4. **Monitor transactions**: Long readers block page reclaim
5. **Compact periodically**: Reclaim space from deletions
6. **Know when to migrate**: Bolt has limits

---

*Next: Bolt's Future - Maintenance, Migration, and Alternatives →*
