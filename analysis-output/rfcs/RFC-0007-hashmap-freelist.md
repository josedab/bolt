# RFC-0007: Hash-Map Based Freelist

**Status:** Draft
**Author:** Codebase Analysis Team
**Created:** November 19, 2025
**Effort:** 6 weeks
**Category:** Long-term

---

## Summary

Replace the sorted slice-based freelist with a hash-map based implementation for O(1) allocation and deallocation operations.

---

## Motivation

The current freelist ([`freelist.go`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/freelist.go)) uses sorted slices:

```go
type freelist struct {
    ids     []pgid          // sorted slice
    pending map[txid][]pgid
    cache   map[pgid]bool
}
```

### Performance Issues

| Operation | Current | Desired |
|-----------|---------|---------|
| allocate(1) | O(n) scan | O(1) |
| allocate(n) | O(n) scan | O(n) or O(1) |
| free() | O(1) | O(1) |
| release() | O(n log n) sort | O(n) |

For large databases with millions of pages, this becomes a bottleneck.

### Current Allocate Code

```go
// freelist.go:65 - O(n) scan
func (f *freelist) allocate(n int) pgid {
    for i, id := range f.ids {  // Scans entire list
        // Find contiguous block
        if (id-initial)+1 == pgid(n) {
            // Remove and return
        }
    }
}
```

---

## Detailed Design

### New Freelist Structure

```go
type freelist struct {
    // Free pages by size class
    sizeClasses map[int]map[pgid]struct{} // size → set of starting page IDs

    // Reverse mapping for O(1) lookup
    pageToSize map[pgid]int // page ID → size of block starting here

    // Pending pages (unchanged)
    pending map[txid][]pgid

    // Total counts
    freeCount    int
    pendingCount int
}
```

### Size Classes

Organize free blocks by size:
- Size 1: Single pages
- Size 2: Two contiguous pages
- Size 4, 8, 16, 32, 64, 128, 256+

### Optimized Allocate

```go
func (f *freelist) allocate(n int) pgid {
    // Find smallest size class that fits
    for size := n; size <= 256; size *= 2 {
        if blocks, ok := f.sizeClasses[size]; ok && len(blocks) > 0 {
            // Get any block from this size class
            var id pgid
            for id = range blocks {
                break
            }

            // Remove from size class
            delete(blocks, id)

            // If block is larger than needed, split and return remainder
            if size > n {
                remainderID := id + pgid(n)
                remainderSize := size - n
                f.addToSizeClass(remainderID, remainderSize)
            }

            delete(f.pageToSize, id)
            f.freeCount -= n
            return id
        }
    }

    // Check large blocks
    if blocks, ok := f.sizeClasses[0]; ok { // 0 = 256+
        for id := range blocks {
            size := f.pageToSize[id]
            if size >= n {
                // Use this block
                delete(blocks, id)
                if size > n {
                    f.addToSizeClass(id+pgid(n), size-n)
                }
                delete(f.pageToSize, id)
                f.freeCount -= n
                return id
            }
        }
    }

    return 0
}
```

### Optimized Free

```go
func (f *freelist) free(txid txid, p *page) {
    count := int(p.overflow) + 1

    // Add to pending
    ids := f.pending[txid]
    for i := 0; i < count; i++ {
        ids = append(ids, p.id+pgid(i))
    }
    f.pending[txid] = ids
    f.pendingCount += count
}
```

### Optimized Release

```go
func (f *freelist) release(txid txid) {
    for tid, ids := range f.pending {
        if tid <= txid {
            // Merge adjacent pages into blocks
            blocks := f.mergePages(ids)

            // Add each block to appropriate size class
            for _, block := range blocks {
                f.addToSizeClass(block.id, block.size)
            }

            f.pendingCount -= len(ids)
            f.freeCount += len(ids)
            delete(f.pending, tid)
        }
    }
}

func (f *freelist) mergePages(ids []pgid) []block {
    if len(ids) == 0 {
        return nil
    }

    // Sort for merging
    sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

    var blocks []block
    start := ids[0]
    size := 1

    for i := 1; i < len(ids); i++ {
        if ids[i] == ids[i-1]+1 {
            size++
        } else {
            blocks = append(blocks, block{start, size})
            start = ids[i]
            size = 1
        }
    }
    blocks = append(blocks, block{start, size})

    return blocks
}
```

### Serialization

```go
func (f *freelist) write(p *page) error {
    // Flatten all size classes to sorted list for compatibility
    var all []pgid
    for _, blocks := range f.sizeClasses {
        for id := range blocks {
            size := f.pageToSize[id]
            for i := 0; i < size; i++ {
                all = append(all, id+pgid(i))
            }
        }
    }
    // ... existing write logic
}

func (f *freelist) read(p *page) {
    // Read as before, then organize into size classes
    // ... existing read logic
    f.organize()
}
```

---

## Example Usage

No API changes. Performance improvement is automatic.

---

## Implementation Plan

### Weeks 1-2: Core Data Structures
1. Implement new freelist struct
2. Implement addToSizeClass, removeFromSizeClass
3. Implement merging logic

### Weeks 3-4: Operations
4. Implement optimized allocate
5. Implement optimized free/release
6. Implement serialization

### Weeks 5-6: Testing
7. Unit tests for all operations
8. Stress tests with large freelists
9. Benchmark comparisons
10. Integration testing

---

## Backwards Compatibility

File format unchanged. Internal optimization only.

---

## Alternatives Considered

### Alternative 1: Bitmap

**Rejected**: Higher memory overhead for sparse freelists.

### Alternative 2: Skip List

**Rejected**: More complex, similar O(log n) performance.

---

## Open Questions

1. **Optimal size class distribution?**
   - Recommendation: Powers of 2 up to 256, then single "large" class

2. **Memory overhead acceptable?**
   - Recommendation: Test with typical databases

---

## Success Criteria

- [ ] O(1) single-page allocation
- [ ] 10x faster allocation for large freelists
- [ ] No regression for small databases
- [ ] File format compatibility maintained

---

## References

- Current freelist: [`freelist.go`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/freelist.go)
- bbolt freelist improvements: [etcd-io/bbolt](https://github.com/etcd-io/bbolt)
