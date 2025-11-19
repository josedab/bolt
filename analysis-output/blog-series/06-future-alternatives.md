# Bolt's Future: Maintenance, Migration, and Alternatives

**Series:** Understanding Bolt
**Post:** 6 of 6
**Reading Time:** 10 minutes
**Commit SHA:** [fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5](https://github.com/boltdb/bolt/tree/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5)

---

## What You'll Learn

- The current state of Bolt maintenance
- When and how to migrate to bbolt
- Alternative embedded databases
- Decision framework for database selection

---

## The State of Bolt

### Project Status

Bolt is in **maintenance mode**. From the README:

> "Bolt is stable, the API is fixed, and the file format is fixed. Full unit test coverage and randomized black box testing are used to ensure database consistency and thread safety. Bolt is currently used in high-load production environments..."

And critically:

> "The original goal of Bolt was to provide a simple pure Go key/value store... The scope of the project was intentionally limited... As such, the project is complete."

This means:
- **No new features**: The API won't change
- **No active development**: Only critical bug fixes
- **File format frozen**: Databases remain compatible

### What This Means for You

**If you're starting a new project**: Consider bbolt instead
**If you have existing Bolt code**: It will continue to work
**If you need active development**: Migrate to bbolt

---

## The bbolt Fork

CoreOS forked Bolt to create [bbolt](https://github.com/etcd-io/bbolt), which is now maintained by the etcd team at the Cloud Native Computing Foundation.

### Key Differences

| Feature | Bolt | bbolt |
|---------|------|-------|
| Active Development | No | Yes |
| Go Modules | No | Yes |
| Context Support | No | Partial |
| New Features | No | Yes |
| File Format | v2 | v2 (compatible) |

### Migration from Bolt to bbolt

Migration is straightforward:

```go
// Before: Bolt
import "github.com/boltdb/bolt"

// After: bbolt
import bolt "go.etcd.io/bbolt"
```

**Database files are compatible**—no data migration needed.

### bbolt Improvements

Recent bbolt enhancements:
- Go modules support
- Improved freelist management
- Better Windows support
- Performance optimizations
- Active bug fixes

---

## Alternative Embedded Databases

### BadgerDB

**Best for:** Write-heavy workloads

```go
import "github.com/dgraph-io/badger/v3"

db, _ := badger.Open(badger.DefaultOptions("/tmp/badger"))
defer db.Close()

// Write
db.Update(func(txn *badger.Txn) error {
    return txn.Set([]byte("key"), []byte("value"))
})

// Read
db.View(func(txn *badger.Txn) error {
    item, _ := txn.Get([]byte("key"))
    item.Value(func(val []byte) error {
        // use val
        return nil
    })
    return nil
})
```

**Trade-offs vs Bolt:**
- ✅ Better write throughput (LSM-tree)
- ✅ Built-in compression
- ✅ Transactions
- ❌ Higher memory usage
- ❌ More complex (compaction, levels)

### LevelDB/RocksDB (via CGO)

**Best for:** Maximum performance with C bindings

```go
import "github.com/syndtr/goleveldb/leveldb"

db, _ := leveldb.OpenFile("/tmp/leveldb", nil)
defer db.Close()

db.Put([]byte("key"), []byte("value"), nil)
data, _ := db.Get([]byte("key"), nil)
```

**Trade-offs vs Bolt:**
- ✅ Excellent write performance
- ✅ Compression
- ❌ No transactions
- ❌ CGO dependency
- ❌ Compaction pauses

### SQLite (via CGO)

**Best for:** SQL queries, complex relationships

```go
import "github.com/mattn/go-sqlite3"

db, _ := sql.Open("sqlite3", "/tmp/test.db")
defer db.Close()

db.Exec("CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT)")
db.Exec("INSERT INTO users (name) VALUES (?)", "Alice")

rows, _ := db.Query("SELECT * FROM users WHERE name = ?", "Alice")
```

**Trade-offs vs Bolt:**
- ✅ Full SQL support
- ✅ Rich query capabilities
- ✅ Mature ecosystem
- ❌ CGO dependency
- ❌ More overhead for simple key/value

### Pebble

**Best for:** CockroachDB-style workloads

```go
import "github.com/cockroachdb/pebble"

db, _ := pebble.Open("/tmp/pebble", &pebble.Options{})
defer db.Close()

db.Set([]byte("key"), []byte("value"), pebble.Sync)
value, closer, _ := db.Get([]byte("key"))
defer closer.Close()
```

**Trade-offs vs Bolt:**
- ✅ Excellent write performance
- ✅ Used in CockroachDB
- ❌ No pure Go (CGO for some features)
- ❌ LSM complexity

---

## Decision Framework

### Choose Bolt/bbolt When:

1. **Read-heavy workload** (>90% reads)
2. **Simple data model** (key/value)
3. **Embedded required** (no server process)
4. **Pure Go required** (no CGO)
5. **Small-medium data** (<10 GB)
6. **Concurrent reads, few writes**
7. **Simplicity valued** (minimal API)

### Choose BadgerDB When:

1. **Write-heavy workload**
2. **Value compression needed**
3. **Large values** (SSTable storage)
4. **Pure Go required**

### Choose LevelDB/RocksDB When:

1. **Maximum performance required**
2. **CGO acceptable**
3. **Point lookups dominate**
4. **Write-heavy workload**

### Choose SQLite When:

1. **Complex queries needed**
2. **Relational data model**
3. **CGO acceptable**
4. **Full-text search needed**
5. **Existing SQL knowledge**

### Choose Client/Server Database When:

1. **Multiple process access**
2. **Network access required**
3. **High availability needed**
4. **Large data (>100 GB)**
5. **Complex operations (joins, aggregations)**

---

## Migration Strategies

### From Bolt to bbolt

**Effort: Trivial**

```go
// 1. Change import
- import "github.com/boltdb/bolt"
+ import bolt "go.etcd.io/bbolt"

// 2. Update go.mod
go get go.etcd.io/bbolt

// 3. That's it! Database files are compatible.
```

### From Bolt to BadgerDB

**Effort: Medium**

```go
// Export from Bolt
func exportBolt(boltDB *bolt.DB, badgerDB *badger.DB) error {
    return boltDB.View(func(tx *bolt.Tx) error {
        return tx.ForEach(func(name []byte, bucket *bolt.Bucket) error {
            return badgerDB.Update(func(txn *badger.Txn) error {
                return bucket.ForEach(func(k, v []byte) error {
                    // Prefix key with bucket name
                    key := append(append(name, ':'), k...)
                    return txn.Set(key, v)
                })
            })
        })
    })
}
```

### From Bolt to SQL

**Effort: High**

Requires schema design and data transformation.

---

## Community and Ecosystem

### Bolt Ecosystem

Despite maintenance mode, Bolt has a rich ecosystem:

**Tools:**
- `bolt` CLI for inspection and repair
- [boltbrowser](https://github.com/br0xen/boltbrowser) - GUI browser

**Libraries:**
- [storm](https://github.com/asdine/storm) - Simple ORM
- [buckets](https://github.com/joyrexus/buckets) - Bucket utilities

**Users:**
- InfluxDB (time-series storage)
- Consul (service discovery)
- Docker (containerd)
- CockroachDB (temporary storage)

### Getting Help

- **GitHub Issues**: [boltdb/bolt/issues](https://github.com/boltdb/bolt/issues)
- **Stack Overflow**: Tag `boltdb`
- **bbolt Issues**: [etcd-io/bbolt/issues](https://github.com/etcd-io/bbolt/issues)

---

## Future Considerations

### What Bolt Won't Get

- Distributed replication
- SQL query language
- Built-in compression
- Active development

### What bbolt May Get

- Improved compaction
- Better observability
- Performance optimizations
- Bug fixes

### Emerging Alternatives

Watch these projects:
- **Pebble**: CockroachDB's storage engine
- **TigerBeetle**: Financial transactions
- **DuckDB**: Analytical queries

---

## Final Recommendations

### For New Projects

1. **Default choice**: bbolt
   - Active maintenance
   - Go modules
   - Compatible with Bolt

2. **Write-heavy**: BadgerDB
   - Better throughput
   - Compression

3. **Need SQL**: SQLite
   - Full query support
   - Mature ecosystem

### For Existing Bolt Users

1. **Working fine?** Stay on Bolt
   - It's stable
   - File format won't change

2. **Need fixes?** Migrate to bbolt
   - Trivial migration
   - Active maintenance

3. **Hitting limits?** Evaluate alternatives
   - Based on specific bottleneck
   - Consider data migration cost

---

## Series Conclusion

Over these six posts, we've explored Bolt from its architecture to its performance characteristics. Key takeaways:

1. **Bolt is simple by design**: It does one thing—embedded key/value storage—and does it well

2. **Memory mapping is the secret sauce**: Zero-copy reads enable exceptional read performance

3. **MVCC enables concurrency**: Multiple readers, single writer, no blocking

4. **Patterns matter**: Batch writes, copy values out, close transactions promptly

5. **Know your limits**: Single writer, no compression, memory-mapped file size

6. **The ecosystem continues**: bbolt provides active development; alternatives exist for different needs

Bolt may be in maintenance mode, but its design principles—simplicity, reliability, and performance—remain relevant. Whether you use Bolt, bbolt, or another database, understanding these fundamentals will serve you well.

---

## Resources

- [Bolt Repository](https://github.com/boltdb/bolt)
- [bbolt Repository](https://github.com/etcd-io/bbolt)
- [BadgerDB](https://github.com/dgraph-io/badger)
- [LevelDB](https://github.com/syndtr/goleveldb)
- [SQLite Go Bindings](https://github.com/mattn/go-sqlite3)

---

*Thank you for reading the Understanding Bolt series!*
