# Bolt Database: Quick Start Analysis Guide

**Read Time:** 10 minutes
**Commit SHA:** fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5

---

## What is Bolt?

Bolt is a **pure Go embedded key/value database** that provides:
- ACID transactions with serializable isolation
- Lock-free MVCC for concurrent reads
- Single-file database storage via memory mapping
- B+tree storage optimized for read-heavy workloads

## Key Concepts in 60 Seconds

```
DB (Database)
 └─ Tx (Transaction)
     └─ Bucket (Named key/value container)
         └─ Key → Value
         └─ Key → Value
         └─ Nested Bucket
             └─ Key → Value
```

### Core Abstractions

| Concept | What It Does | Source File |
|---------|--------------|-------------|
| `DB` | Main database handle, manages file and transactions | `db.go:45` |
| `Tx` | Read-only or read-write transaction | `tx.go:24` |
| `Bucket` | Named collection of key/value pairs | `bucket.go:36` |
| `Cursor` | Iterator for traversing bucket keys | `cursor.go:18` |

## 5-Minute Code Example

```go
package main

import (
    "log"
    "github.com/boltdb/bolt"
)

func main() {
    // Open database (creates if not exists)
    db, err := bolt.Open("my.db", 0600, nil)
    if err != nil {
        log.Fatal(err)
    }
    defer db.Close()

    // Write data
    err = db.Update(func(tx *bolt.Tx) error {
        bucket, err := tx.CreateBucketIfNotExists([]byte("users"))
        if err != nil {
            return err
        }
        return bucket.Put([]byte("john"), []byte("john@example.com"))
    })
    if err != nil {
        log.Fatal(err)
    }

    // Read data
    err = db.View(func(tx *bolt.Tx) error {
        bucket := tx.Bucket([]byte("users"))
        value := bucket.Get([]byte("john"))
        log.Printf("john's email: %s", value)
        return nil
    })
    if err != nil {
        log.Fatal(err)
    }
}
```

## Architecture at a Glance

```
┌─────────────────────────────────────┐
│           Application               │
├─────────────────────────────────────┤
│    DB.View() / DB.Update()          │  ← Transaction API
├─────────────────────────────────────┤
│  Bucket.Get() / Put() / Delete()    │  ← Key/Value API
├─────────────────────────────────────┤
│         B+tree Navigation           │  ← Cursor Operations
├─────────────────────────────────────┤
│      Page Management (Freelist)     │  ← Storage Layer
├─────────────────────────────────────┤
│     Memory-Mapped File (mmap)       │  ← OS Interface
├─────────────────────────────────────┤
│         Single Database File        │  ← Disk
└─────────────────────────────────────┘
```

## Performance Characteristics

### What Bolt Does Well
- **Read-heavy workloads**: Zero-copy reads via mmap
- **Range scans**: B+tree provides ordered iteration
- **Concurrent reads**: Unlimited readers, no blocking
- **Small-medium databases**: Up to a few GB works great

### What Bolt Struggles With
- **Write-heavy workloads**: Single writer at a time
- **Large values**: No compression, uses raw bytes
- **Huge databases**: Memory mapping limits practical size

## Critical Files to Understand

1. **`db.go`** (1,037 lines) - Database lifecycle, transactions, mmap management
2. **`tx.go`** (686 lines) - Transaction commit/rollback, consistency checks
3. **`bucket.go`** (777 lines) - Key/value operations, nested buckets
4. **`cursor.go`** (400 lines) - B+tree traversal
5. **`node.go`** (604 lines) - In-memory B+tree node representation
6. **`freelist.go`** (252 lines) - Page allocation and recycling

## Common Patterns

### Pattern 1: Read-Only Transactions
```go
db.View(func(tx *bolt.Tx) error {
    // Read operations here
    // Transaction auto-rollbacks on return
    return nil
})
```

### Pattern 2: Read-Write Transactions
```go
db.Update(func(tx *bolt.Tx) error {
    // Write operations here
    // Transaction auto-commits on nil return
    // Transaction auto-rollbacks on error return
    return nil
})
```

### Pattern 3: Batch Writes (Performance)
```go
db.Batch(func(tx *bolt.Tx) error {
    // Combines multiple goroutine calls into single transaction
    return nil
})
```

### Pattern 4: Iteration
```go
db.View(func(tx *bolt.Tx) error {
    b := tx.Bucket([]byte("users"))
    c := b.Cursor()
    for k, v := c.First(); k != nil; k, v = c.Next() {
        // Process each key/value
    }
    return nil
})
```

## Project Status

**Bolt is in maintenance mode.** The author (Ben Johnson) has stated:
> "The project is complete. API is fixed, file format is fixed."

For active development, consider the [CoreOS bbolt fork](https://github.com/etcd-io/bbolt).

## Where to Go Next

1. **Deep Dive**: Read `blog-series/01-architecture-overview.md`
2. **Patterns**: See `blog-series/03-patterns-practices.md`
3. **Improvements**: Review `rfcs/00-prioritization-matrix.md`
4. **Diagrams**: Check `diagrams/architecture-overview.mermaid`

## Quick Reference

| Operation | Method | Transaction Type |
|-----------|--------|------------------|
| Open database | `bolt.Open()` | N/A |
| Close database | `db.Close()` | N/A |
| Read data | `db.View()` | Read-only |
| Write data | `db.Update()` | Read-write |
| Batch writes | `db.Batch()` | Read-write |
| Get value | `bucket.Get(key)` | Either |
| Set value | `bucket.Put(key, value)` | Read-write |
| Delete value | `bucket.Delete(key)` | Read-write |
| Iterate | `bucket.Cursor()` | Either |
| Backup | `tx.WriteTo(writer)` | Read-only |

---

*This quick start guide provides an overview of Bolt's architecture and usage. For detailed analysis, see the full documentation in this directory.*
