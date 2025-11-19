# Deep Dive: The B+tree Storage Engine

**Series:** Understanding Bolt
**Post:** 2 of 6
**Reading Time:** 14 minutes
**Commit SHA:** [fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5](https://github.com/boltdb/bolt/tree/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5)

---

## What You'll Learn

- How B+trees work and why Bolt uses them
- The structure of pages and how data is serialized
- Node operations: splits, merges, and rebalancing
- How the freelist manages page allocation

---

## Introduction

In the previous post, we explored Bolt's architecture from 30,000 feet. Now let's zoom in to the heart of the system: the B+tree storage engine. Understanding how Bolt organizes data on disk will help you write more efficient code and debug performance issues.

---

## Why B+trees?

Bolt stores data in a B+tree, a self-balancing tree data structure optimized for systems that read and write large blocks of data. Compared to alternatives:

| Structure | Lookup | Range Scan | Insert | Use Case |
|-----------|--------|------------|--------|----------|
| Hash table | O(1) | O(n) | O(1) | Point queries |
| Binary tree | O(log n) | O(n) | O(log n) | In-memory |
| B+tree | O(log n) | O(k) | O(log n) | Disk storage |
| LSM tree | O(log n) | O(n) | O(1) amortized | Write-heavy |

B+trees excel for Bolt's use case because:
1. **Ordered data**: Keys are sorted, enabling efficient range scans
2. **Disk-optimized**: High branching factor means fewer disk reads
3. **Stable performance**: Logarithmic time for all operations

---

## B+tree Fundamentals

A B+tree has two types of nodes:

**Branch nodes**: Contain keys and pointers to child nodes
**Leaf nodes**: Contain keys and values (actual data)

```
                    [30 | 60]           ← Branch node
                   /    |    \
           [10|20]   [40|50]   [70|80]  ← Leaf nodes
```

Key properties:
- All data resides in leaf nodes
- Leaf nodes are linked for efficient range scans
- The tree is always balanced (same depth everywhere)
- Nodes have minimum fill requirements (preventing sparse trees)

---

## Page Structure

Bolt organizes data into fixed-size pages (typically 4KB, matching the OS page size). Every page has a header:

```go
// page.go:30
type page struct {
    id       pgid   // page number
    flags    uint16 // page type
    count    uint16 // number of elements
    overflow uint32 // number of overflow pages
    ptr      uintptr // start of data
}
```

### Page Types

| Flag | Type | Purpose |
|------|------|---------|
| 0x01 | Branch | Internal B+tree nodes |
| 0x02 | Leaf | Data-containing nodes |
| 0x04 | Meta | Database metadata |
| 0x10 | Freelist | Free page tracking |

Let's visualize a leaf page:

```
┌────────────────────────────────────┐
│ Header (16 bytes)                  │
│ id=5, flags=0x02, count=3          │
├────────────────────────────────────┤
│ Element headers (3 × 16 bytes)     │
│ [pos=48, ksize=4, vsize=10]        │
│ [pos=62, ksize=5, vsize=12]        │
│ [pos=79, ksize=3, vsize=8]         │
├────────────────────────────────────┤
│ Key/Value data                     │
│ "key1" + "value12345"              │
│ "key22" + "value67890ab"           │
│ "key3" + "value999"                │
└────────────────────────────────────┘
```

### Page Elements

Each element type has a different structure:

```go
// Branch page element (page.go:96)
type branchPageElement struct {
    pos   uint32 // key offset
    ksize uint32 // key size
    pgid  pgid   // child page ID
}

// Leaf page element (page.go:109)
type leafPageElement struct {
    flags uint32 // element flags (is this a bucket?)
    pos   uint32 // key offset
    ksize uint32 // key size
    vsize uint32 // value size
}
```

---

## Nodes: In-Memory Representation

When Bolt modifies data, it deserializes pages into `node` structs ([`node.go:11`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/node.go#L11)):

```go
type node struct {
    bucket     *Bucket
    isLeaf     bool
    unbalanced bool
    spilled    bool
    key        []byte
    pgid       pgid
    parent     *node
    children   nodes
    inodes     inodes
}

type inode struct {
    flags uint32
    pgid  pgid
    key   []byte
    value []byte
}
```

The separation between pages (on-disk) and nodes (in-memory) is crucial for copy-on-write semantics:

1. **Read transaction**: Access pages directly from mmap (zero-copy)
2. **Write transaction**: Deserialize pages to nodes, modify nodes, serialize back to new pages

---

## Reading Data: Cursor Navigation

When you call `bucket.Get(key)`, Bolt uses a cursor to search the B+tree:

```go
// cursor.go:152
func (c *Cursor) seek(seek []byte) (key []byte, value []byte, flags uint32) {
    c.stack = c.stack[:0]
    c.search(seek, c.bucket.root)
    // ...
}
```

The search is a classic B+tree traversal:

```go
// cursor.go:252
func (c *Cursor) search(key []byte, pgid pgid) {
    p, n := c.bucket.pageNode(pgid)

    if e.isLeaf() {
        c.nsearch(key)  // binary search in leaf
        return
    }

    // Binary search in branch to find child
    if n != nil {
        c.searchNode(key, n)
    } else {
        c.searchPage(key, p)
    }
}
```

The cursor maintains a stack of page references representing the path from root to current position:

```
Stack: [
    {page: root_branch, index: 1},
    {page: child_branch, index: 3},
    {page: leaf, index: 7}
]
```

This stack enables efficient forward and backward iteration.

---

## Writing Data: The Modify-Spill-Write Pattern

Writing data follows a three-phase pattern:

### Phase 1: Modify
Changes are made to in-memory nodes:

```go
// node.go:115
func (n *node) put(oldKey, newKey, value []byte, pgid pgid, flags uint32) {
    // Binary search for position
    index := sort.Search(len(n.inodes), func(i int) bool {
        return bytes.Compare(n.inodes[i].key, oldKey) != -1
    })

    // Insert or update
    if !exact {
        n.inodes = append(n.inodes, inode{})
        copy(n.inodes[index+1:], n.inodes[index:])
    }

    inode := &n.inodes[index]
    inode.key = newKey
    inode.value = value
}
```

### Phase 2: Spill
On commit, nodes are written to new pages:

```go
// node.go:337
func (n *node) spill() error {
    // Spill children first
    for i := 0; i < len(n.children); i++ {
        if err := n.children[i].spill(); err != nil {
            return err
        }
    }

    // Split into multiple nodes if too large
    var nodes = n.split(tx.db.pageSize)

    for _, node := range nodes {
        // Free old page
        if node.pgid > 0 {
            tx.db.freelist.free(tx.meta.txid, tx.page(node.pgid))
        }

        // Allocate new page
        p, _ := tx.allocate((node.size() / tx.db.pageSize) + 1)
        node.write(p)
    }

    return nil
}
```

### Phase 3: Write to Disk

```go
// tx.go:473
func (tx *Tx) write() error {
    // Sort pages by ID for sequential writes
    pages := make(pages, 0, len(tx.pages))
    for _, p := range tx.pages {
        pages = append(pages, p)
    }
    sort.Sort(pages)

    // Write each page
    for _, p := range pages {
        offset := int64(p.id) * int64(tx.db.pageSize)
        if _, err := tx.db.ops.writeAt(buf, offset); err != nil {
            return err
        }
    }

    // Sync to disk
    if !tx.db.NoSync {
        if err := fdatasync(tx.db); err != nil {
            return err
        }
    }

    return nil
}
```

---

## Node Splitting

When a node grows too large, it's split into multiple nodes:

```go
// node.go:270
func (n *node) splitTwo(pageSize int) (*node, *node) {
    // Skip if node fits in one page
    if len(n.inodes) <= (minKeysPerPage*2) || n.sizeLessThan(pageSize) {
        return n, nil
    }

    // Calculate split point based on fill percent
    var fillPercent = n.bucket.FillPercent
    threshold := int(float64(pageSize) * fillPercent)
    splitIndex, _ := n.splitIndex(threshold)

    // Create new node for second half
    next := &node{bucket: n.bucket, isLeaf: n.isLeaf, parent: n.parent}
    n.parent.children = append(n.parent.children, next)

    // Split the inodes
    next.inodes = n.inodes[splitIndex:]
    n.inodes = n.inodes[:splitIndex]

    return n, next
}
```

Visualized:

```
Before split:
[key1 | key2 | key3 | key4 | key5 | key6]  (too large)

After split with 50% fill:
[key1 | key2 | key3]  [key4 | key5 | key6]
         ↓                     ↓
     Child A               Child B

Parent gets new key:
[... | key4 | ...]
       ↓
   pointer to Child B
```

---

## Node Rebalancing

After deletions, nodes may become too small and need rebalancing:

```go
// node.go:407
func (n *node) rebalance() {
    if !n.unbalanced {
        return
    }
    n.unbalanced = false

    // Skip if node is large enough
    var threshold = n.bucket.tx.db.pageSize / 4
    if n.size() > threshold && len(n.inodes) > n.minKeys() {
        return
    }

    // Merge with sibling
    if useNextSibling {
        n.inodes = append(n.inodes, target.inodes...)
        n.parent.del(target.key)
        delete(n.bucket.nodes, target.pgid)
        target.free()
    } else {
        target.inodes = append(target.inodes, n.inodes...)
        n.parent.del(n.key)
        delete(n.bucket.nodes, n.pgid)
        n.free()
    }

    // Recursively rebalance parent
    n.parent.rebalance()
}
```

---

## The Freelist: Page Allocation

The freelist ([`freelist.go:11`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/freelist.go#L11)) tracks available pages:

```go
type freelist struct {
    ids     []pgid          // available page IDs
    pending map[txid][]pgid // pages freed by transactions
    cache   map[pgid]bool   // fast lookup
}
```

### Allocation

```go
// freelist.go:65
func (f *freelist) allocate(n int) pgid {
    // Find contiguous block of n pages
    var initial, previd pgid
    for i, id := range f.ids {
        if previd == 0 || id-previd != 1 {
            initial = id
        }

        if (id-initial)+1 == pgid(n) {
            // Found! Remove from freelist
            f.ids = f.ids[i+1:]
            return initial
        }
        previd = id
    }

    return 0 // No contiguous block found
}
```

### Two-Phase Freeing

Pages can't be immediately reused because read transactions may still reference them:

```go
// freelist.go:109
func (f *freelist) free(txid txid, p *page) {
    // Add to pending for this transaction
    ids := f.pending[txid]
    for id := p.id; id <= p.id+pgid(p.overflow); id++ {
        ids = append(ids, id)
        f.cache[id] = true
    }
    f.pending[txid] = ids
}

// freelist.go:131
func (f *freelist) release(txid txid) {
    // Move pending to available when all readers have finished
    for tid, ids := range f.pending {
        if tid <= txid {
            f.ids = append(f.ids, ids...)
            delete(f.pending, tid)
        }
    }
    sort.Sort(pgids(f.ids))
}
```

---

## Commit Sequence

Let's trace through a complete commit ([`tx.go:144`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/tx.go#L144)):

```go
func (tx *Tx) Commit() error {
    // 1. Rebalance nodes after deletions
    tx.root.rebalance()

    // 2. Spill nodes to pages
    if err := tx.root.spill(); err != nil {
        return err
    }

    // 3. Free and reallocate freelist page
    tx.db.freelist.free(tx.meta.txid, tx.db.page(tx.meta.freelist))
    p, _ := tx.allocate((tx.db.freelist.size() / tx.db.pageSize) + 1)
    tx.db.freelist.write(p)
    tx.meta.freelist = p.id

    // 4. Grow file if needed
    if tx.meta.pgid > opgid {
        tx.db.grow(int(tx.meta.pgid+1) * tx.db.pageSize)
    }

    // 5. Write dirty pages
    if err := tx.write(); err != nil {
        return err
    }

    // 6. Write meta page
    if err := tx.writeMeta(); err != nil {
        return err
    }

    return nil
}
```

The key insight is that the meta page is written **last**. This is what enables crash recovery: if we crash before the meta page is written, the old meta page (with the old transaction ID) remains authoritative, and the partially-written data is ignored.

---

## Performance Implications

Understanding the storage engine helps you optimize:

### Read Performance
- **Sequential scans are fast**: Pages are typically contiguous
- **Binary search is efficient**: O(log₂(elements per page)) per level
- **Mmap means zero-copy**: Reading doesn't allocate memory

### Write Performance
- **Batch writes**: Each commit has overhead (fsync, meta write)
- **Sequential writes are faster**: Pages sorted by ID before writing
- **Fill percent matters**: 50% default leaves room for inserts

### Memory Usage
- **Nodes cache modified pages**: Large transactions use more memory
- **Mmap counts toward virtual memory**: Monitor with process stats
- **Freelist size**: Many small deletions can fragment the freelist

---

## Key Takeaways

1. **B+trees optimize for disk**: High branching factor minimizes I/O
2. **Pages are the storage unit**: Fixed-size blocks simplify management
3. **Nodes are the modification unit**: Copy-on-write for safety
4. **Splits handle growth**: Nodes divide when they exceed page size
5. **Rebalancing handles shrinkage**: Nodes merge when too small
6. **Freelist enables MVCC**: Deferred page recycling for concurrent readers
7. **Meta page commit is atomic**: Last write ensures crash recovery

---

## Further Reading

- [B-tree Wikipedia](https://en.wikipedia.org/wiki/B%2B_tree)
- [Database Internals Book](https://www.databass.dev/)
- [CMU Database Course](https://15445.courses.cs.cmu.edu/)

---

*Next: Patterns and Best Practices →*
