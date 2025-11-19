package bolt

import (
	"math/rand"
	"reflect"
	"sort"
	"testing"
	"unsafe"
)

// Ensure that a page is added to a transaction's freelist.
func TestFreelist_free(t *testing.T) {
	f := newFreelist()
	f.free(100, &page{id: 12})
	if !reflect.DeepEqual([]pgid{12}, f.pending[100]) {
		t.Fatalf("exp=%v; got=%v", []pgid{12}, f.pending[100])
	}
}

// Ensure that a page and its overflow is added to a transaction's freelist.
func TestFreelist_free_overflow(t *testing.T) {
	f := newFreelist()
	f.free(100, &page{id: 12, overflow: 3})
	if exp := []pgid{12, 13, 14, 15}; !reflect.DeepEqual(exp, f.pending[100]) {
		t.Fatalf("exp=%v; got=%v", exp, f.pending[100])
	}
}

// Ensure that a transaction's free pages can be released.
func TestFreelist_release(t *testing.T) {
	f := newFreelist()
	f.free(100, &page{id: 12, overflow: 1})
	f.free(100, &page{id: 9})
	f.free(102, &page{id: 39})
	f.release(100)
	f.release(101)

	ids := f.getAllFreeIDs()
	sort.Sort(pgids(ids))
	if exp := []pgid{9, 12, 13}; !reflect.DeepEqual(exp, ids) {
		t.Fatalf("exp=%v; got=%v", exp, ids)
	}

	f.release(102)
	ids = f.getAllFreeIDs()
	sort.Sort(pgids(ids))
	if exp := []pgid{9, 12, 13, 39}; !reflect.DeepEqual(exp, ids) {
		t.Fatalf("exp=%v; got=%v", exp, ids)
	}
}

// Ensure that a freelist can find contiguous blocks of pages.
func TestFreelist_allocate(t *testing.T) {
	f := newFreelist()
	// Organize pages: 3, 4, 5, 6, 7, 9, 12, 13, 18
	f.organize([]pgid{3, 4, 5, 6, 7, 9, 12, 13, 18})
	f.reindex()

	if id := int(f.allocate(3)); id != 3 {
		t.Fatalf("exp=3; got=%v", id)
	}
	if id := int(f.allocate(1)); id != 6 {
		t.Fatalf("exp=6; got=%v", id)
	}
	if id := int(f.allocate(3)); id != 0 {
		t.Fatalf("exp=0; got=%v", id)
	}
	if id := int(f.allocate(2)); id != 12 {
		t.Fatalf("exp=12; got=%v", id)
	}
	if id := int(f.allocate(1)); id != 7 {
		t.Fatalf("exp=7; got=%v", id)
	}
	if id := int(f.allocate(0)); id != 0 {
		t.Fatalf("exp=0; got=%v", id)
	}
	if id := int(f.allocate(0)); id != 0 {
		t.Fatalf("exp=0; got=%v", id)
	}

	ids := f.getAllFreeIDs()
	sort.Sort(pgids(ids))
	if exp := []pgid{9, 18}; !reflect.DeepEqual(exp, ids) {
		t.Fatalf("exp=%v; got=%v", exp, ids)
	}

	if id := int(f.allocate(1)); id != 9 {
		t.Fatalf("exp=9; got=%v", id)
	}
	if id := int(f.allocate(1)); id != 18 {
		t.Fatalf("exp=18; got=%v", id)
	}
	if id := int(f.allocate(1)); id != 0 {
		t.Fatalf("exp=0; got=%v", id)
	}

	ids = f.getAllFreeIDs()
	sort.Sort(pgids(ids))
	if exp := []pgid{}; !reflect.DeepEqual(exp, ids) {
		t.Fatalf("exp=%v; got=%v", exp, ids)
	}
}

// Ensure that a freelist can deserialize from a freelist page.
func TestFreelist_read(t *testing.T) {
	// Create a page.
	var buf [4096]byte
	page := (*page)(unsafe.Pointer(&buf[0]))
	page.flags = freelistPageFlag
	page.count = 2

	// Insert 2 page ids.
	ids := (*[3]pgid)(unsafe.Pointer(&page.ptr))
	ids[0] = 23
	ids[1] = 50

	// Deserialize page into a freelist.
	f := newFreelist()
	f.read(page)

	// Ensure that there are two page ids in the freelist.
	freeIDs := f.getAllFreeIDs()
	sort.Sort(pgids(freeIDs))
	if exp := []pgid{23, 50}; !reflect.DeepEqual(exp, freeIDs) {
		t.Fatalf("exp=%v; got=%v", exp, freeIDs)
	}
}

// Ensure that a freelist can serialize into a freelist page.
func TestFreelist_write(t *testing.T) {
	// Create a freelist and write it to a page.
	var buf [4096]byte
	f := newFreelist()
	f.organize([]pgid{12, 39})
	f.pending[100] = []pgid{28, 11}
	f.pending[101] = []pgid{3}
	f.pendingCount = 3
	f.reindex()

	p := (*page)(unsafe.Pointer(&buf[0]))
	if err := f.write(p); err != nil {
		t.Fatal(err)
	}

	// Read the page back out.
	f2 := newFreelist()
	f2.read(p)

	// Ensure that the freelist is correct.
	// All pages should be present and in reverse order.
	ids := f2.getAllFreeIDs()
	sort.Sort(pgids(ids))
	if exp := []pgid{3, 11, 12, 28, 39}; !reflect.DeepEqual(exp, ids) {
		t.Fatalf("exp=%v; got=%v", exp, ids)
	}
}

func Benchmark_FreelistRelease10K(b *testing.B)    { benchmark_FreelistRelease(b, 10000) }
func Benchmark_FreelistRelease100K(b *testing.B)   { benchmark_FreelistRelease(b, 100000) }
func Benchmark_FreelistRelease1000K(b *testing.B)  { benchmark_FreelistRelease(b, 1000000) }
func Benchmark_FreelistRelease10000K(b *testing.B) { benchmark_FreelistRelease(b, 10000000) }

func benchmark_FreelistRelease(b *testing.B, size int) {
	ids := randomPgids(size)
	pending := randomPgids(len(ids) / 400)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f := newFreelist()
		f.organize(ids)
		f.pending[1] = pending
		f.pendingCount = len(pending)
		f.reindex()
		f.release(1)
	}
}

func randomPgids(n int) []pgid {
	rand.Seed(42)
	pgids := make(pgids, n)
	for i := range pgids {
		pgids[i] = pgid(rand.Int63())
	}
	sort.Sort(pgids)
	return pgids
}

// Test size class assignment
func TestFreelist_getSizeClass(t *testing.T) {
	tests := []struct {
		size     int
		expected int
	}{
		{1, 1},
		{2, 2},
		{3, 4},
		{4, 4},
		{5, 8},
		{8, 8},
		{9, 16},
		{16, 16},
		{17, 32},
		{100, 128},
		{200, 256},
		{256, 256},
		{257, 0}, // Large blocks use class 0
		{1000, 0},
	}

	for _, tt := range tests {
		result := getSizeClass(tt.size)
		if result != tt.expected {
			t.Errorf("getSizeClass(%d) = %d; want %d", tt.size, result, tt.expected)
		}
	}
}

// Test block merging
func TestFreelist_mergePages(t *testing.T) {
	f := newFreelist()

	// Test with non-contiguous pages
	ids := []pgid{1, 3, 4, 5, 10, 11}
	blocks := f.mergePages(ids)

	expected := []block{
		{1, 1},
		{3, 3},
		{10, 2},
	}

	if len(blocks) != len(expected) {
		t.Fatalf("expected %d blocks; got %d", len(expected), len(blocks))
	}

	for i, b := range blocks {
		if b.id != expected[i].id || b.size != expected[i].size {
			t.Errorf("block %d: expected {%d, %d}; got {%d, %d}",
				i, expected[i].id, expected[i].size, b.id, b.size)
		}
	}
}

// Test large block allocation
func TestFreelist_allocate_large(t *testing.T) {
	f := newFreelist()

	// Create a large block of 500 contiguous pages
	ids := make([]pgid, 500)
	for i := range ids {
		ids[i] = pgid(100 + i)
	}
	f.organize(ids)
	f.reindex()

	// Allocate 300 pages
	id := f.allocate(300)
	if id != 100 {
		t.Fatalf("expected id=100; got=%v", id)
	}

	// Should have 200 pages remaining starting at 400
	if f.freeCount != 200 {
		t.Fatalf("expected freeCount=200; got=%v", f.freeCount)
	}

	// Allocate remaining 200 pages
	id = f.allocate(200)
	if id != 400 {
		t.Fatalf("expected id=400; got=%v", id)
	}

	if f.freeCount != 0 {
		t.Fatalf("expected freeCount=0; got=%v", f.freeCount)
	}
}

// Test that allocate properly splits blocks
func TestFreelist_allocate_split(t *testing.T) {
	f := newFreelist()

	// Create a block of 10 contiguous pages
	ids := []pgid{10, 11, 12, 13, 14, 15, 16, 17, 18, 19}
	f.organize(ids)
	f.reindex()

	// Allocate 3 pages - should get 10, 11, 12
	id := f.allocate(3)
	if id != 10 {
		t.Fatalf("expected id=10; got=%v", id)
	}

	// Should have 7 pages remaining
	if f.freeCount != 7 {
		t.Fatalf("expected freeCount=7; got=%v", f.freeCount)
	}

	// Allocate 2 more - should get 13, 14
	id = f.allocate(2)
	if id != 13 {
		t.Fatalf("expected id=13; got=%v", id)
	}

	// Should have 5 pages remaining
	if f.freeCount != 5 {
		t.Fatalf("expected freeCount=5; got=%v", f.freeCount)
	}
}

// Test freelist with multiple size classes
func TestFreelist_multiple_size_classes(t *testing.T) {
	f := newFreelist()

	// Create blocks of different sizes
	// Single pages: 100, 200, 300
	// Two-page block: 400, 401
	// Five-page block: 500, 501, 502, 503, 504
	ids := []pgid{100, 200, 300, 400, 401, 500, 501, 502, 503, 504}
	f.organize(ids)
	f.reindex()

	// Total should be 10
	if f.freeCount != 10 {
		t.Fatalf("expected freeCount=10; got=%v", f.freeCount)
	}

	// Allocate 1 - should get 100 (smallest)
	id := f.allocate(1)
	if id != 100 {
		t.Fatalf("expected id=100; got=%v", id)
	}

	// Allocate 2 - should get 400 (smallest 2-page block)
	id = f.allocate(2)
	if id != 400 {
		t.Fatalf("expected id=400; got=%v", id)
	}

	// Allocate 3 - should get 500 (from 5-page block, split remainder)
	id = f.allocate(3)
	if id != 500 {
		t.Fatalf("expected id=500; got=%v", id)
	}

	// Remaining should be: 200, 300, 503, 504 = 4 pages
	if f.freeCount != 4 {
		t.Fatalf("expected freeCount=4; got=%v", f.freeCount)
	}
}

// Test rollback functionality
func TestFreelist_rollback(t *testing.T) {
	f := newFreelist()

	// Free some pages
	f.free(100, &page{id: 10, overflow: 2})
	if f.pendingCount != 3 {
		t.Fatalf("expected pendingCount=3; got=%v", f.pendingCount)
	}

	// Rollback
	f.rollback(100)

	if f.pendingCount != 0 {
		t.Fatalf("expected pendingCount=0; got=%v", f.pendingCount)
	}

	// Pages should no longer be in cache
	if f.freed(10) || f.freed(11) || f.freed(12) {
		t.Fatal("pages should not be in cache after rollback")
	}
}

// Test freed check
func TestFreelist_freed(t *testing.T) {
	f := newFreelist()

	// Organize some free pages
	f.organize([]pgid{10, 11, 12})
	f.reindex()

	// Check freed status
	if !f.freed(10) || !f.freed(11) || !f.freed(12) {
		t.Fatal("pages should be marked as freed")
	}

	if f.freed(9) || f.freed(13) {
		t.Fatal("other pages should not be marked as freed")
	}
}

// Benchmark single-page allocation (the main optimization target)
func Benchmark_FreelistAllocate1(b *testing.B) {
	// Create a freelist with many single-page blocks
	ids := make([]pgid, 10000)
	for i := range ids {
		ids[i] = pgid(i * 2) // Non-contiguous to create single blocks
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f := newFreelist()
		f.organize(ids)
		f.reindex()

		// Allocate single pages
		for j := 0; j < 1000; j++ {
			f.allocate(1)
		}
	}
}

// Benchmark allocation from large freelist
func Benchmark_FreelistAllocate_Large(b *testing.B) {
	// Create a large freelist with mixed block sizes
	var ids []pgid
	for i := 0; i < 100000; i++ {
		ids = append(ids, pgid(i+2))
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f := newFreelist()
		f.organize(ids)
		f.reindex()

		// Allocate various sizes
		f.allocate(1)
		f.allocate(10)
		f.allocate(100)
		f.allocate(1000)
	}
}
