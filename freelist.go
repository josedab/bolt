package bolt

import (
	"fmt"
	"sort"
	"unsafe"
)

// block represents a contiguous block of pages.
type block struct {
	id   pgid
	size int
}

// freelist represents a list of all pages that are available for allocation.
// It uses a hash-map based implementation for O(1) allocation and deallocation.
// It also tracks pages that have been freed but are still in use by open transactions.
type freelist struct {
	// Free pages by size class: size → set of starting page IDs
	// Size class 0 is used for blocks of 256+ pages
	sizeClasses map[int]map[pgid]struct{}

	// Reverse mapping for O(1) lookup: page ID → size of block starting here
	pageToSize map[pgid]int

	// Pending pages mapping of soon-to-be free page ids by tx.
	pending map[txid][]pgid

	// Fast lookup of all free and pending page ids.
	cache map[pgid]bool

	// Total counts for quick access
	freeCount    int
	pendingCount int
}

// sizeClassThresholds defines the size class boundaries.
// Each value represents the maximum size for that class.
// Size class 0 represents blocks >= 256 pages.
var sizeClassThresholds = []int{1, 2, 4, 8, 16, 32, 64, 128, 256}

// newFreelist returns an empty, initialized freelist.
func newFreelist() *freelist {
	f := &freelist{
		sizeClasses: make(map[int]map[pgid]struct{}),
		pageToSize:  make(map[pgid]int),
		pending:     make(map[txid][]pgid),
		cache:       make(map[pgid]bool),
	}
	// Initialize size classes
	for _, size := range sizeClassThresholds {
		f.sizeClasses[size] = make(map[pgid]struct{})
	}
	f.sizeClasses[0] = make(map[pgid]struct{}) // Large blocks (256+)
	return f
}

// size returns the size of the page after serialization.
func (f *freelist) size() int {
	n := f.count()
	if n >= 0xFFFF {
		// The first element will be used to store the count. See freelist.write.
		n++
	}
	return pageHeaderSize + (int(unsafe.Sizeof(pgid(0))) * n)
}

// count returns count of pages on the freelist
func (f *freelist) count() int {
	return f.free_count() + f.pending_count()
}

// free_count returns count of free pages
func (f *freelist) free_count() int {
	return f.freeCount
}

// pending_count returns count of pending pages
func (f *freelist) pending_count() int {
	return f.pendingCount
}

// copyall copies into dst a list of all free ids and all pending ids in one sorted list.
// f.count returns the minimum length required for dst.
func (f *freelist) copyall(dst []pgid) {
	m := make(pgids, 0, f.pending_count())
	for _, list := range f.pending {
		m = append(m, list...)
	}
	sort.Sort(m)

	// Get all free page IDs
	freeIDs := f.getAllFreeIDs()
	sort.Sort(pgids(freeIDs))

	mergepgids(dst, freeIDs, m)
}

// getAllFreeIDs returns all free page IDs as a slice.
func (f *freelist) getAllFreeIDs() []pgid {
	ids := make([]pgid, 0, f.freeCount)
	for _, blocks := range f.sizeClasses {
		for id := range blocks {
			size := f.pageToSize[id]
			for i := 0; i < size; i++ {
				ids = append(ids, id+pgid(i))
			}
		}
	}
	return ids
}

// getSizeClass returns the appropriate size class for a given block size.
func getSizeClass(size int) int {
	if size > 256 {
		return 0 // Large blocks
	}
	// Find smallest power of 2 >= size
	for _, threshold := range sizeClassThresholds {
		if size <= threshold {
			return threshold
		}
	}
	return 0
}

// addToSizeClass adds a block to the appropriate size class.
func (f *freelist) addToSizeClass(id pgid, size int) {
	sizeClass := getSizeClass(size)
	f.sizeClasses[sizeClass][id] = struct{}{}
	f.pageToSize[id] = size
}

// removeFromSizeClass removes a block from its size class.
func (f *freelist) removeFromSizeClass(id pgid) {
	size, ok := f.pageToSize[id]
	if !ok {
		return
	}
	sizeClass := getSizeClass(size)
	delete(f.sizeClasses[sizeClass], id)
	delete(f.pageToSize, id)
}

// getSmallestID returns the smallest page ID from a set.
func getSmallestID(blocks map[pgid]struct{}) pgid {
	var smallest pgid
	first := true
	for id := range blocks {
		if first || id < smallest {
			smallest = id
			first = false
		}
	}
	return smallest
}

// allocate returns the starting page id of a contiguous list of pages of a given size.
// If a contiguous block cannot be found then 0 is returned.
// To maintain backwards compatibility, it always returns the smallest page ID
// among all suitable blocks.
func (f *freelist) allocate(n int) pgid {
	if n <= 0 || f.freeCount == 0 {
		return 0
	}

	// Find the smallest page ID across all suitable size classes
	var bestID pgid
	var bestSize int
	var bestSizeClass int
	found := false

	// Check all size classes that can satisfy the request
	for _, threshold := range sizeClassThresholds {
		if threshold < n {
			continue
		}
		blocks := f.sizeClasses[threshold]
		for id := range blocks {
			size := f.pageToSize[id]
			if size >= n && (!found || id < bestID) {
				bestID = id
				bestSize = size
				bestSizeClass = threshold
				found = true
			}
		}
	}

	// Also check large blocks (size class 0)
	for id := range f.sizeClasses[0] {
		size := f.pageToSize[id]
		if size >= n && (!found || id < bestID) {
			bestID = id
			bestSize = size
			bestSizeClass = 0
			found = true
		}
	}

	if !found {
		return 0
	}

	// Remove from size class
	delete(f.sizeClasses[bestSizeClass], bestID)
	delete(f.pageToSize, bestID)

	// If block is larger than needed, split and return remainder
	if bestSize > n {
		remainderID := bestID + pgid(n)
		remainderSize := bestSize - n
		f.addToSizeClass(remainderID, remainderSize)
	}

	// Update free count
	f.freeCount -= n

	// Remove from cache
	for i := pgid(0); i < pgid(n); i++ {
		delete(f.cache, bestID+pgid(i))
	}

	return bestID
}

// free releases a page and its overflow for a given transaction id.
// If the page is already free then a panic will occur.
func (f *freelist) free(txid txid, p *page) {
	if p.id <= 1 {
		panic(fmt.Sprintf("cannot free page 0 or 1: %d", p.id))
	}

	// Free page and all its overflow pages.
	var ids = f.pending[txid]
	count := int(p.overflow) + 1
	for id := p.id; id <= p.id+pgid(p.overflow); id++ {
		// Verify that page is not already free.
		if f.cache[id] {
			panic(fmt.Sprintf("page %d already freed", id))
		}

		// Add to the freelist and cache.
		ids = append(ids, id)
		f.cache[id] = true
	}
	f.pending[txid] = ids
	f.pendingCount += count
}

// release moves all page ids for a transaction id (or older) to the freelist.
func (f *freelist) release(txid txid) {
	for tid, ids := range f.pending {
		if tid <= txid {
			// Merge adjacent pages into blocks
			blocks := f.mergePages(ids)

			// Add each block to appropriate size class
			for _, b := range blocks {
				f.addToSizeClass(b.id, b.size)
			}

			f.pendingCount -= len(ids)
			f.freeCount += len(ids)
			delete(f.pending, tid)
		}
	}
}

// mergePages merges a list of page IDs into contiguous blocks.
func (f *freelist) mergePages(ids []pgid) []block {
	if len(ids) == 0 {
		return nil
	}

	// Sort for merging
	sorted := make([]pgid, len(ids))
	copy(sorted, ids)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })

	var blocks []block
	start := sorted[0]
	size := 1

	for i := 1; i < len(sorted); i++ {
		if sorted[i] == sorted[i-1]+1 {
			size++
		} else {
			blocks = append(blocks, block{start, size})
			start = sorted[i]
			size = 1
		}
	}
	blocks = append(blocks, block{start, size})

	return blocks
}

// rollback removes the pages from a given pending tx.
func (f *freelist) rollback(txid txid) {
	// Remove page ids from cache.
	ids := f.pending[txid]
	for _, id := range ids {
		delete(f.cache, id)
	}
	f.pendingCount -= len(ids)

	// Remove pages from pending list.
	delete(f.pending, txid)
}

// freed returns whether a given page is in the free list.
func (f *freelist) freed(pgid pgid) bool {
	return f.cache[pgid]
}

// read initializes the freelist from a freelist page.
func (f *freelist) read(p *page) {
	// If the page.count is at the max uint16 value (64k) then it's considered
	// an overflow and the size of the freelist is stored as the first element.
	idx, count := 0, int(p.count)
	if count == 0xFFFF {
		idx = 1
		count = int(((*[maxAllocSize]pgid)(unsafe.Pointer(&p.ptr)))[0])
	}

	// Copy the list of page ids from the freelist.
	if count == 0 {
		// Reset to empty state
		f.sizeClasses = make(map[int]map[pgid]struct{})
		for _, size := range sizeClassThresholds {
			f.sizeClasses[size] = make(map[pgid]struct{})
		}
		f.sizeClasses[0] = make(map[pgid]struct{})
		f.pageToSize = make(map[pgid]int)
		f.freeCount = 0
	} else {
		ids := ((*[maxAllocSize]pgid)(unsafe.Pointer(&p.ptr)))[idx : idx+count]
		sortedIDs := make([]pgid, len(ids))
		copy(sortedIDs, ids)

		// Make sure they're sorted.
		sort.Sort(pgids(sortedIDs))

		// Organize into size classes
		f.organize(sortedIDs)
	}

	// Rebuild the page cache.
	f.reindex()
}

// organize takes a sorted list of page IDs and organizes them into size classes.
func (f *freelist) organize(ids []pgid) {
	// Reset size classes
	f.sizeClasses = make(map[int]map[pgid]struct{})
	for _, size := range sizeClassThresholds {
		f.sizeClasses[size] = make(map[pgid]struct{})
	}
	f.sizeClasses[0] = make(map[pgid]struct{})
	f.pageToSize = make(map[pgid]int)
	f.freeCount = 0

	if len(ids) == 0 {
		return
	}

	// Merge into contiguous blocks
	blocks := f.mergePages(ids)

	// Add each block to appropriate size class
	for _, b := range blocks {
		f.addToSizeClass(b.id, b.size)
		f.freeCount += b.size
	}
}

// write writes the page ids onto a freelist page. All free and pending ids are
// saved to disk since in the event of a program crash, all pending ids will
// become free.
func (f *freelist) write(p *page) error {
	// Update the header flag.
	p.flags |= freelistPageFlag

	// The page.count can only hold up to 64k elements so if we overflow that
	// number then we handle it by putting the size in the first element.
	lenids := f.count()
	if lenids == 0 {
		p.count = uint16(lenids)
	} else if lenids < 0xFFFF {
		p.count = uint16(lenids)
		f.copyall(((*[maxAllocSize]pgid)(unsafe.Pointer(&p.ptr)))[:])
	} else {
		p.count = 0xFFFF
		((*[maxAllocSize]pgid)(unsafe.Pointer(&p.ptr)))[0] = pgid(lenids)
		f.copyall(((*[maxAllocSize]pgid)(unsafe.Pointer(&p.ptr)))[1:])
	}

	return nil
}

// reload reads the freelist from a page and filters out pending items.
func (f *freelist) reload(p *page) {
	f.read(p)

	// Build a cache of only pending pages.
	pcache := make(map[pgid]bool)
	for _, pendingIDs := range f.pending {
		for _, pendingID := range pendingIDs {
			pcache[pendingID] = true
		}
	}

	// Get all current free IDs
	allIDs := f.getAllFreeIDs()

	// Filter out pending pages
	var filteredIDs []pgid
	for _, id := range allIDs {
		if !pcache[id] {
			filteredIDs = append(filteredIDs, id)
		}
	}

	// Sort and reorganize
	sort.Sort(pgids(filteredIDs))
	f.organize(filteredIDs)

	// Once the available list is rebuilt then rebuild the free cache so that
	// it includes the available and pending free pages.
	f.reindex()
}

// reindex rebuilds the free cache based on available and pending free lists.
func (f *freelist) reindex() {
	f.cache = make(map[pgid]bool, f.freeCount+f.pendingCount)

	// Add all free pages to cache
	for _, blocks := range f.sizeClasses {
		for id := range blocks {
			size := f.pageToSize[id]
			for i := 0; i < size; i++ {
				f.cache[id+pgid(i)] = true
			}
		}
	}

	// Add pending pages to cache
	for _, pendingIDs := range f.pending {
		for _, pendingID := range pendingIDs {
			f.cache[pendingID] = true
		}
	}
}
