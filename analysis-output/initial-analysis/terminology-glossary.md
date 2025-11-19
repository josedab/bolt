# Terminology Glossary

**Commit SHA:** fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5

---

## Core Concepts

### B+tree
A self-balancing tree data structure that maintains sorted data and allows searches, sequential access, insertions, and deletions in O(log n) time. Unlike B-trees, B+trees store all data in leaf nodes with internal nodes only containing keys for navigation. Bolt uses this structure because:
- Efficient for range scans (leaves are linked)
- Optimized for disk access (high branching factor)
- Good cache locality

**Source:** Industry-standard data structure (Comer, 1979)

---

### Bucket
A named container for key/value pairs within a Bolt database. Buckets can be nested (buckets within buckets) and provide namespace isolation.

```go
// Create a bucket
bucket, _ := tx.CreateBucket([]byte("users"))

// Nested bucket
subBucket, _ := bucket.CreateBucket([]byte("admins"))
```

**Source:** `bucket.go:36`

---

### Commit
The process of persisting transaction changes to disk. In Bolt, this involves:
1. Rebalancing modified nodes
2. Spilling nodes to pages
3. Writing dirty pages
4. Updating meta page
5. Calling fsync

**Source:** `tx.go:144`

---

### Copy-on-Write (COW)
A strategy where modified data is written to new locations rather than overwriting existing data. Bolt uses COW for:
- Transaction isolation (readers see consistent snapshots)
- Crash recovery (original data preserved until commit)
- Concurrent access (no locking for reads)

**Source:** Foundational database concept

---

### Cursor
An iterator for traversing key/value pairs in sorted order within a bucket. Maintains a stack of page references for B+tree traversal.

```go
c := bucket.Cursor()
for k, v := c.First(); k != nil; k, v = c.Next() {
    // Process key/value
}
```

**Source:** `cursor.go:18`

---

### DB (Database)
The main handle to a Bolt database. Manages the memory-mapped file, transactions, and page allocation.

**Source:** `db.go:45`

---

## Page Concepts

### Page
The fundamental unit of storage in Bolt. Each page is typically 4KB (OS page size) and can be one of four types:
- **Meta page**: Database metadata
- **Freelist page**: List of free pages
- **Branch page**: Internal B+tree nodes
- **Leaf page**: Data-containing B+tree nodes

**Source:** `page.go:30`

---

### Page ID (pgid)
A 64-bit unsigned integer uniquely identifying a page within the database file. Page IDs start at 0 (meta0) and increment.

```go
type pgid uint64
```

**Source:** `page.go:28`

---

### Meta Page
Special pages (always pages 0 and 1) that store database metadata:
- Magic number (0xED0CDAED)
- Version number
- Page size
- Root bucket location
- Freelist location
- Transaction ID
- Checksum

Bolt maintains two meta pages for crash recovery; the one with the higher valid transaction ID is authoritative.

**Source:** `db.go:970`

---

### Freelist
A list of page IDs that are available for allocation. Tracks both immediately available pages and pages pending release (waiting for read transactions to complete).

**Source:** `freelist.go:11`

---

### Overflow Pages
When data exceeds a single page, additional contiguous pages are allocated. The `overflow` field in the page header indicates how many additional pages follow.

**Source:** `page.go:34`

---

## Node Concepts

### Node
An in-memory representation of a B+tree page. Nodes are created when pages are modified and written back during commit.

**Source:** `node.go:11`

---

### Inode
An internal node entry containing:
- Flags (e.g., is this a bucket?)
- Page ID (for branch nodes)
- Key bytes
- Value bytes (for leaf nodes)

**Source:** `node.go:597`

---

### Leaf Node
A B+tree node that contains actual key/value data. In Bolt, all data resides in leaf nodes.

**Source:** Indicated by `leafPageFlag` (0x02)

---

### Branch Node
A B+tree node that contains only keys and child page references. Used for navigation, not data storage.

**Source:** Indicated by `branchPageFlag` (0x01)

---

### Spill
The process of writing in-memory nodes to disk pages during commit. Includes splitting nodes that exceed page size.

**Source:** `node.go:337`

---

### Rebalance
The process of merging undersized nodes after deletions to maintain B+tree invariants.

**Source:** `node.go:407`

---

## Transaction Concepts

### Transaction (Tx)
A unit of work that provides ACID guarantees. Bolt supports:
- **Read-only transactions**: Can run concurrently
- **Read-write transactions**: Only one at a time

**Source:** `tx.go:24`

---

### Transaction ID (txid)
A monotonically increasing 64-bit identifier for transactions. Used for MVCC and page lifecycle management.

```go
type txid uint64
```

**Source:** `tx.go:14`

---

### MVCC (Multi-Version Concurrency Control)
A concurrency control method that maintains multiple versions of data to allow concurrent reads without blocking writes. In Bolt:
- Readers see a consistent snapshot at transaction start
- Writers don't block readers
- Readers don't block writers
- Only one writer at a time

**Source:** Foundational database concept

---

### Managed Transaction
A transaction created via `View()` or `Update()` that is automatically committed or rolled back based on the closure's return value.

**Source:** `db.go:581`

---

### Batch
A mechanism to combine multiple concurrent write operations into a single transaction for better performance.

```go
db.Batch(func(tx *bolt.Tx) error {
    // This may be called multiple times
    return nil
})
```

**Source:** `db.go:660`

---

## File and Memory Concepts

### Memory-Mapped File (mmap)
A technique that maps a file directly into virtual memory, allowing the database to access file contents as if they were in memory. Benefits:
- Zero-copy reads
- OS manages page caching
- Lazy loading

**Source:** `db.go:243`

---

### fsync / fdatasync
System calls to flush file data to physical storage. Bolt uses these after commit to ensure durability.

**Source:** Platform-specific files

---

### File Lock (flock)
Advisory lock on the database file to prevent multiple processes from writing simultaneously.
- **Exclusive lock**: For read-write access
- **Shared lock**: For read-only access

**Source:** `bolt_unix.go`, `bolt_windows.go`

---

## Configuration Concepts

### Fill Percent
The percentage of a page that should be filled before splitting. Default is 50%, which balances between space efficiency and avoiding excessive splits during sequential inserts.

```go
bucket.FillPercent = 0.9 // 90% for append-only workloads
```

**Source:** `bucket.go:33`

---

### Options
Configuration passed to `Open()`:
- `Timeout`: Lock wait time
- `NoGrowSync`: Skip fsync on file growth
- `ReadOnly`: Open for reading only
- `MmapFlags`: Custom mmap flags
- `InitialMmapSize`: Pre-allocate mmap size

**Source:** `db.go:894`

---

## Statistics Concepts

### Stats
Database-level statistics including freelist size and transaction counts.

**Source:** `db.go:929`

---

### TxStats
Transaction-level statistics including page allocations, node operations, and timing.

**Source:** `tx.go:626`

---

### BucketStats
Bucket-level statistics including page counts, key counts, and depth.

**Source:** `bucket.go:729`

---

## Error Concepts

### Sentinel Errors
Pre-defined error values for comparison:

| Error | Meaning |
|-------|---------|
| `ErrDatabaseNotOpen` | DB accessed before Open() |
| `ErrTimeout` | Lock acquisition timeout |
| `ErrTxClosed` | Operation on closed transaction |
| `ErrBucketNotFound` | Bucket doesn't exist |
| `ErrKeyTooLarge` | Key exceeds 32KB |
| `ErrValueTooLarge` | Value exceeds 2GB |

**Source:** `errors.go`

---

## Algorithm Concepts

### Binary Search
Used throughout Bolt for efficient key lookup in sorted node inodes. Go's `sort.Search()` provides the implementation.

**Source:** `cursor.go:276`, `node.go:126`

---

### Merge Sort
Used for combining free page lists efficiently.

**Source:** `page.go:159`

---

## Related Terms

### LMDB
Lightning Memory-Mapped Database - the C library that inspired Bolt's design. Created by Howard Chu for OpenLDAP.

### bbolt
A fork of Bolt maintained by CoreOS/etcd that provides continued development and additional features.

### ACID
Database properties:
- **Atomicity**: All or nothing transactions
- **Consistency**: Valid state transitions
- **Isolation**: Concurrent transactions don't interfere
- **Durability**: Committed data survives crashes

---

*This glossary defines project-specific terminology and database concepts to help developers understand the Bolt codebase.*
