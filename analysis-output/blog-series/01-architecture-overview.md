# Understanding Bolt: Architecture and Core Concepts

**Series:** Understanding Bolt
**Post:** 1 of 6
**Reading Time:** 12 minutes
**Commit SHA:** [fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5](https://github.com/boltdb/bolt/tree/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5)

---

## What You'll Learn

- How Bolt's architecture achieves simplicity without sacrificing reliability
- The core abstractions and how they relate to each other
- Key design trade-offs and why they were made
- When Bolt is the right choice for your project

---

## Introduction

Sometimes the best software is the software that does less. In a world of distributed databases, complex query languages, and feature-laden ORMs, Bolt stands out by being refreshingly simple: it's a key/value store. That's it. No SQL, no replication, no server process—just a library that reads and writes data to a file.

But don't let the simplicity fool you. Under the hood, Bolt employs sophisticated algorithms and careful engineering to provide ACID transactions, concurrent access, and crash recovery. Let's explore how it achieves this.

---

## A Brief History

Bolt was created by Ben Johnson as a pure Go port of LMDB (Lightning Memory-Mapped Database), a C library developed by Howard Chu for OpenLDAP. The goal was to bring LMDB's performance characteristics—particularly its exceptional read performance—to the Go ecosystem without CGO dependencies.

The project reached stability in 2014 and has been used in production by companies including Shopify, Heroku, InfluxDB, and HashiCorp's Consul. In 2017, Ben Johnson declared the project complete and placed it in maintenance mode. Today, active development continues in the [bbolt fork](https://github.com/etcd-io/bbolt) maintained by the etcd team.

---

## High-Level Architecture

Bolt's architecture can be understood as four layers:

```
┌─────────────────────────────────────┐
│          Application Code           │
├─────────────────────────────────────┤
│     Transaction API (View/Update)   │  ← db.go
├─────────────────────────────────────┤
│  Bucket/Cursor (Key/Value Access)   │  ← bucket.go, cursor.go
├─────────────────────────────────────┤
│    B+tree (Nodes, Pages, Freelist)  │  ← node.go, page.go, freelist.go
├─────────────────────────────────────┤
│   Memory-Mapped File (OS Kernel)    │  ← bolt_unix.go, bolt_windows.go
└─────────────────────────────────────┘
```

### Layer 1: Application Code
Your code interacts with Bolt through a small, clean API.

### Layer 2: Transaction API
The `DB` type provides transaction management via `View()` for reads and `Update()` for writes. This layer ensures ACID properties.

### Layer 3: Key/Value Access
`Bucket` and `Cursor` provide the interface for storing and retrieving data. Buckets are named containers; cursors enable iteration.

### Layer 4: Storage Engine
The B+tree implementation handles data organization, page management, and crash recovery.

---

## Core Abstractions

Let's examine each of Bolt's core types and how they work together.

### DB: The Database Handle

The `DB` struct ([`db.go:45`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/db.go#L45)) is your entry point to everything:

```go
type DB struct {
    path     string
    file     *os.File
    dataref  []byte       // mmap'ed readonly
    meta0    *meta
    meta1    *meta
    pageSize int
    freelist *freelist
    rwtx     *Tx          // current write transaction
    txs      []*Tx        // active read transactions

    // Locks
    rwlock   sync.Mutex   // single writer
    metalock sync.Mutex   // meta page access
    mmaplock sync.RWMutex // mmap during remapping
}
```

Opening a database is straightforward:

```go
db, err := bolt.Open("my.db", 0600, nil)
if err != nil {
    log.Fatal(err)
}
defer db.Close()
```

The `Open()` function ([`db.go:150`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/db.go#L150)) performs several critical operations:
1. Opens or creates the file
2. Acquires an exclusive file lock (prevents corruption from multiple processes)
3. Memory-maps the file for efficient access
4. Loads the freelist for page allocation

### Tx: Transactions

Bolt provides fully serializable ACID transactions through the `Tx` type ([`tx.go:24`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/tx.go#L24)):

```go
type Tx struct {
    writable bool
    managed  bool
    db       *DB
    meta     *meta         // snapshot of metadata
    root     Bucket        // root bucket
    pages    map[pgid]*page // dirty page cache
}
```

There are two ways to create transactions:

**Read-only transactions** with `View()`:
```go
err := db.View(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    value := bucket.Get([]byte("john"))
    fmt.Printf("john = %s\n", value)
    return nil
})
```

**Read-write transactions** with `Update()`:
```go
err := db.Update(func(tx *bolt.Tx) error {
    bucket, _ := tx.CreateBucketIfNotExists([]byte("users"))
    return bucket.Put([]byte("john"), []byte("john@example.com"))
})
```

The key insight is that `View()` and `Update()` are *managed* transactions—they automatically commit or rollback based on your closure's return value. This pattern prevents common errors like forgetting to commit or rollback.

### Bucket: Named Key/Value Containers

Buckets ([`bucket.go:36`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/bucket.go#L36)) organize your data:

```go
type Bucket struct {
    *bucket                     // on-disk header
    tx       *Tx                // parent transaction
    buckets  map[string]*Bucket // sub-bucket cache
    rootNode *node              // materialized B+tree root
    nodes    map[pgid]*node     // node cache
}
```

Buckets support nested organization:

```go
err := db.Update(func(tx *bolt.Tx) error {
    // Create nested structure
    users, _ := tx.CreateBucketIfNotExists([]byte("users"))
    admins, _ := users.CreateBucketIfNotExists([]byte("admins"))

    return admins.Put([]byte("alice"), []byte("alice@admin.com"))
})
```

### Cursor: Iteration

The `Cursor` ([`cursor.go:18`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/cursor.go#L18)) provides ordered iteration through a bucket:

```go
err := db.View(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    cursor := bucket.Cursor()

    // Iterate all keys
    for k, v := cursor.First(); k != nil; k, v = cursor.Next() {
        fmt.Printf("%s: %s\n", k, v)
    }

    // Seek to specific prefix
    prefix := []byte("user_")
    for k, v := cursor.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, v = cursor.Next() {
        fmt.Printf("%s: %s\n", k, v)
    }

    return nil
})
```

---

## The Magic of Memory-Mapped Files

Bolt's exceptional read performance comes from memory-mapped files. Instead of copying data from disk to application memory, Bolt maps the file directly into its address space:

```go
// Simplified from db.go:276
func mmap(db *DB, size int) error {
    b, err := syscall.Mmap(
        int(db.file.Fd()),
        0,
        size,
        syscall.PROT_READ,
        syscall.MAP_SHARED,
    )
    db.dataref = b
    return err
}
```

This provides:
- **Zero-copy reads**: Data goes directly from OS page cache to your application
- **Automatic caching**: The OS manages which pages stay in memory
- **Lazy loading**: Pages are only loaded when accessed

The trade-off is that your database size is limited by available address space (not an issue on 64-bit systems) and that very large databases may cause memory pressure.

---

## MVCC: Concurrent Access Without Locks

Bolt uses Multi-Version Concurrency Control (MVCC) to allow concurrent access:

- **Multiple readers**: Any number of read transactions can run simultaneously
- **Single writer**: Only one write transaction at a time
- **No reader/writer blocking**: Readers don't block writers; writers don't block readers

This is achieved through copy-on-write semantics. When a write transaction modifies data, it writes to new pages rather than overwriting existing ones. Read transactions continue to see their consistent snapshot until they complete.

Here's how it works:

```
Time →
         ┌─────────┐
Reader 1 │ Read Tx │ sees pages 5, 6, 7
         └─────────┘
              ┌─────────┐
Writer        │Write Tx │ modifies data, writes to pages 8, 9, 10
              └─────────┘
                   ┌─────────┐
Reader 2           │ Read Tx │ sees pages 8, 9, 10
                   └─────────┘
```

The freelist manages this by tracking "pending" pages—pages that have been freed but are still referenced by active read transactions.

---

## File Format and Crash Recovery

Bolt's file format is designed for crash recovery:

```
┌──────────────────┐ Page 0
│    Meta Page 0   │
├──────────────────┤ Page 1
│    Meta Page 1   │
├──────────────────┤ Page 2
│   Freelist Page  │
├──────────────────┤ Page 3
│   Root Bucket    │
├──────────────────┤
│   Data Pages...  │
└──────────────────┘
```

The dual meta pages are key to crash recovery. Each commit alternates which meta page is updated:

1. Transaction writes all data pages
2. Transaction writes new meta page with incremented txid
3. fsync ensures durability

If a crash occurs mid-commit, Bolt recovers by using the meta page with the highest valid transaction ID. The partially-written pages are simply orphaned and reclaimed.

---

## Design Trade-offs

Understanding Bolt's trade-offs helps you decide if it's right for your use case:

### Trade-off 1: Single Writer
**What it means**: Only one goroutine can write at a time
**Why**: Simplifies concurrency, eliminates write conflicts
**Impact**: Write-heavy workloads may bottleneck
**Mitigation**: Use `Batch()` to combine writes

### Trade-off 2: No Compression
**What it means**: Values are stored as-is
**Why**: Simplicity, predictable performance
**Impact**: Larger database files
**Mitigation**: Compress values at application level

### Trade-off 3: No Query Language
**What it means**: No SQL or query planning
**Why**: Minimal overhead, predictable performance
**Impact**: Complex queries require manual implementation
**Mitigation**: Build secondary indexes in buckets

### Trade-off 4: Maintenance Mode
**What it means**: No new features
**Why**: Project declared complete
**Impact**: Bugs may not be fixed
**Mitigation**: Consider bbolt fork for active development

---

## When to Choose Bolt

Bolt excels in these scenarios:
- **Read-heavy workloads**: Zero-copy reads are exceptionally fast
- **Embedded applications**: No server process to manage
- **Small to medium datasets**: Up to a few GB
- **Simple data models**: Key/value with nested buckets
- **Go projects**: Native Go, no CGO

Consider alternatives when:
- **Write-heavy workloads**: Single writer can bottleneck
- **Complex queries**: Need SQL or query language
- **Large datasets**: Memory mapping becomes unwieldy
- **Distributed systems**: Need replication

---

## Key Takeaways

1. **Bolt's simplicity is intentional**: It does one thing well—embedded key/value storage
2. **Memory mapping provides speed**: Zero-copy reads with OS-managed caching
3. **MVCC enables concurrency**: Multiple readers with snapshot isolation
4. **Copy-on-write ensures safety**: Crash recovery through dual meta pages
5. **Trade-offs are explicit**: Single writer, no compression, maintenance mode

In the next post, we'll dive deep into Bolt's B+tree storage engine to understand exactly how data is organized on disk.

---

## Further Reading

- [Original LMDB Paper](http://www.lmdb.tech/doc/)
- [Bolt README](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/README.md)
- [Ben Johnson's Blog](https://medium.com/@benbjohnson)

---

*Next: Deep Dive into the B+tree Storage Engine →*
