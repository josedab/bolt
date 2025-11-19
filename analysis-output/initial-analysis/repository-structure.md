# Repository Structure Analysis

**Commit SHA:** fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5

---

## Directory Tree

```
bolt/
├── Core Library Files
│   ├── db.go              (1,037 lines)  # Main database controller
│   ├── tx.go              (686 lines)    # Transaction handling
│   ├── bucket.go          (777 lines)    # Key/value bucket operations
│   ├── cursor.go          (400 lines)    # B+tree cursor/iterator
│   ├── node.go            (604 lines)    # In-memory B+tree nodes
│   ├── page.go            (197 lines)    # On-disk page structure
│   ├── freelist.go        (252 lines)    # Free page management
│   ├── errors.go          (72 lines)     # Error definitions
│   └── doc.go             (~50 lines)    # Package documentation
│
├── Platform-Specific Files
│   ├── bolt_unix.go       (89 lines)     # Unix file locking
│   ├── bolt_unix_solaris.go (90 lines)   # Solaris-specific
│   ├── bolt_windows.go    (144 lines)    # Windows file locking
│   ├── bolt_linux.go      (~10 lines)    # Linux mmap flags
│   ├── bolt_openbsd.go    (~20 lines)    # OpenBSD specifics
│   ├── bolt_386.go        (~10 lines)    # 32-bit x86
│   ├── bolt_amd64.go      (~10 lines)    # 64-bit x86
│   ├── bolt_arm.go        (~10 lines)    # ARM 32-bit
│   ├── bolt_arm64.go      (~10 lines)    # ARM 64-bit
│   ├── bolt_ppc.go        (~10 lines)    # PowerPC 32-bit
│   ├── bolt_ppc64.go      (~10 lines)    # PowerPC 64-bit
│   ├── bolt_ppc64le.go    (~10 lines)    # PowerPC 64-bit LE
│   ├── bolt_s390x.go      (~10 lines)    # IBM System z
│   └── boltsync_unix.go   (~20 lines)    # Unix fsync flags
│
├── Test Files
│   ├── db_test.go         (1,545 lines)  # Database tests
│   ├── bucket_test.go     (1,909 lines)  # Bucket tests
│   ├── tx_test.go         (716 lines)    # Transaction tests
│   ├── cursor_test.go     (817 lines)    # Cursor tests
│   ├── freelist_test.go   (158 lines)    # Freelist tests
│   ├── node_test.go       (156 lines)    # Node tests
│   ├── page_test.go       (~50 lines)    # Page tests
│   ├── simulation_test.go (329 lines)    # Stress/fuzz tests
│   └── quick_test.go      (~100 lines)   # Property-based tests
│
├── Command-Line Tool
│   └── cmd/bolt/
│       ├── main.go        (1,740 lines)  # CLI implementation
│       └── main_test.go   (356 lines)    # CLI tests
│
├── Configuration Files
│   ├── Makefile           # Build automation
│   ├── appveyor.yml       # Windows CI
│   ├── .gitignore         # Git exclusions
│   └── LICENSE            # MIT License
│
└── Documentation
    └── README.md          (~936 lines)   # Comprehensive docs
```

---

## File Descriptions

### Core Library Files

#### `db.go` (1,037 lines)
The main database controller responsible for:
- Database opening/closing (`Open()`, `Close()`)
- Memory mapping management (`mmap()`, `munmap()`)
- Transaction creation (`Begin()`, `View()`, `Update()`, `Batch()`)
- File locking and synchronization
- Database statistics tracking

**Key Types:**
- `DB` - Main database struct
- `Options` - Configuration options
- `Stats` - Database statistics
- `meta` - File metadata structure

**Key Functions:**
- `Open()` - Opens/creates database file
- `Begin()` - Starts a new transaction
- `View()` - Executes read-only transaction
- `Update()` - Executes read-write transaction
- `Batch()` - Batches multiple writes

#### `tx.go` (686 lines)
Transaction handling including:
- Read-only and read-write transactions
- Commit and rollback operations
- Consistency checking
- Database backup/copy

**Key Types:**
- `Tx` - Transaction struct
- `TxStats` - Transaction statistics

**Key Functions:**
- `init()` - Initializes transaction state
- `Commit()` - Persists changes to disk
- `Rollback()` - Discards transaction
- `WriteTo()` - Copies database to writer
- `Check()` - Consistency verification

#### `bucket.go` (777 lines)
Key/value bucket operations:
- CRUD operations (Get, Put, Delete)
- Nested bucket support
- Auto-incrementing sequences
- Bucket statistics

**Key Types:**
- `Bucket` - Bucket struct
- `bucket` - On-disk bucket header
- `BucketStats` - Bucket statistics

**Key Functions:**
- `CreateBucket()` / `CreateBucketIfNotExists()`
- `DeleteBucket()`
- `Get()`, `Put()`, `Delete()`
- `ForEach()` - Iterate all keys
- `Stats()` - Get bucket statistics

#### `cursor.go` (400 lines)
B+tree cursor for iteration:
- Bidirectional navigation
- Binary search for seeking
- Stack-based tree traversal

**Key Types:**
- `Cursor` - Cursor struct
- `elemRef` - Page/node reference

**Key Functions:**
- `First()`, `Last()` - Move to extremes
- `Next()`, `Prev()` - Navigate
- `Seek()` - Jump to key
- `Delete()` - Remove current item

#### `node.go` (604 lines)
In-memory B+tree node representation:
- Reading from/writing to pages
- Node splitting and merging
- Rebalancing operations

**Key Types:**
- `node` - In-memory node struct
- `inode` - Individual key/value entry
- `nodes`, `inodes` - Slice types

**Key Functions:**
- `put()`, `del()` - Modify node
- `read()`, `write()` - Serialize/deserialize
- `split()`, `splitTwo()` - Split oversized nodes
- `rebalance()` - Merge undersized nodes
- `spill()` - Write dirty nodes to pages

#### `page.go` (197 lines)
On-disk page structure:
- Page header and element layout
- Branch and leaf page elements
- Page ID sorting utilities

**Key Types:**
- `page` - Page header struct
- `branchPageElement` - Branch node entry
- `leafPageElement` - Leaf node entry
- `pgid` - Page ID type

**Key Constants:**
- `branchPageFlag`, `leafPageFlag`, `metaPageFlag`, `freelistPageFlag`

#### `freelist.go` (252 lines)
Free page management:
- Page allocation
- Page freeing with pending state
- Transaction-aware page recycling

**Key Type:**
- `freelist` - Free page tracker

**Key Functions:**
- `allocate()` - Get free pages
- `free()` - Mark pages for freeing
- `release()` - Complete page freeing
- `rollback()` - Undo freeing on rollback

#### `errors.go` (72 lines)
Error definitions for all package errors:
- Database errors (invalid, timeout, checksum)
- Transaction errors (closed, not writable)
- Data errors (key/value size, bucket not found)

---

### Platform-Specific Files

These files handle platform differences:

| File | Purpose |
|------|---------|
| `bolt_unix.go` | flock() file locking for Unix |
| `bolt_windows.go` | LockFileEx() for Windows |
| `bolt_linux.go` | Linux-specific mmap flags |
| `bolt_openbsd.go` | OpenBSD sync behavior |
| `bolt_*arch*.go` | Architecture-specific constants |

---

### Test Files

Comprehensive test coverage:

| File | Tests | Coverage Area |
|------|-------|---------------|
| `db_test.go` | 50+ | Database lifecycle, mmap, stats |
| `bucket_test.go` | 70+ | CRUD, nested buckets, iteration |
| `tx_test.go` | 30+ | Commit, rollback, Copy |
| `cursor_test.go` | 40+ | Navigation, seeking |
| `simulation_test.go` | 3 | Randomized stress tests |
| `freelist_test.go` | 10+ | Allocation, freeing |
| `node_test.go` | 10+ | Node operations |

---

### Command-Line Tool

`cmd/bolt/main.go` provides database inspection:

| Command | Description |
|---------|-------------|
| `bench` | Run synthetic benchmarks |
| `check` | Verify database integrity |
| `compact` | Defragment database |
| `dump` | Export all data |
| `info` | Show database metadata |
| `pages` | List pages with types |
| `stats` | Generate usage statistics |

---

## Code Metrics Summary

| Category | Files | Lines |
|----------|-------|-------|
| Core Library | 9 | ~4,100 |
| Platform-Specific | 14 | ~500 |
| Tests | 9 | ~5,800 |
| CLI Tool | 2 | ~2,100 |
| **Total** | **34** | **~12,500** |

---

## File Dependencies

```
db.go
 ├─ tx.go
 │   ├─ bucket.go
 │   │   ├─ cursor.go
 │   │   └─ node.go
 │   └─ page.go
 ├─ freelist.go
 │   └─ page.go
 └─ errors.go
```

---

*This document maps the repository structure and explains the purpose of each file for easier codebase navigation.*
