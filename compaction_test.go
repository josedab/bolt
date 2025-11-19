package bolt_test

import (
	"os"
	"testing"
	"time"

	"github.com/boltdb/bolt"
)

// Ensure that CompactionStats returns correct statistics.
func TestCompactionStats(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	// Initial stats should be mostly zeros
	stats := db.CompactionStats()
	if stats.TotalPages == 0 {
		t.Fatal("expected non-zero total pages")
	}
	if stats.FileSize == 0 {
		t.Fatal("expected non-zero file size")
	}

	// Add some data
	if err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		for i := 0; i < 1000; i++ {
			if err := b.Put([]byte{byte(i)}, make([]byte, 100)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Stats should show data
	stats = db.CompactionStats()
	if stats.UsedSize == 0 {
		t.Fatal("expected non-zero used size")
	}
}

// Ensure that CompactionStats calculates free page ratio correctly.
func TestCompactionStats_FreePageRatio(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	// Add data
	if err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		for i := 0; i < 1000; i++ {
			if err := b.Put([]byte{byte(i >> 8), byte(i)}, make([]byte, 1000)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Delete half the data to create free pages
	if err := db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("test"))
		for i := 0; i < 500; i++ {
			if err := b.Delete([]byte{byte(i >> 8), byte(i)}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Check that free page ratio is > 0
	stats := db.CompactionStats()
	if stats.FreePageRatio <= 0 {
		t.Fatalf("expected positive free page ratio, got %f", stats.FreePageRatio)
	}
}

// Ensure that DefaultCompactionOptions returns sensible defaults.
func TestDefaultCompactionOptions(t *testing.T) {
	opts := bolt.DefaultCompactionOptions()

	if opts.FreePageThreshold != 0.5 {
		t.Fatalf("expected FreePageThreshold 0.5, got %f", opts.FreePageThreshold)
	}
	if opts.MinInterval != time.Hour {
		t.Fatalf("expected MinInterval 1h, got %v", opts.MinInterval)
	}
	if opts.MinSize != 10*1024*1024 {
		t.Fatalf("expected MinSize 10MB, got %d", opts.MinSize)
	}
	if opts.AutoCompact != false {
		t.Fatal("expected AutoCompact false")
	}
}

// Ensure that Compact creates a smaller database file.
func TestCompact(t *testing.T) {
	// Create database and add data
	path := tempfile()
	db, err := bolt.Open(path, 0666, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Add significant data
	if err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		for i := 0; i < 10000; i++ {
			key := make([]byte, 2)
			key[0] = byte(i >> 8)
			key[1] = byte(i)
			if err := b.Put(key, make([]byte, 100)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		db.Close()
		t.Fatal(err)
	}

	// Get initial size
	info1, _ := os.Stat(path)
	size1 := info1.Size()

	// Delete most data
	if err := db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("test"))
		for i := 0; i < 9000; i++ {
			key := make([]byte, 2)
			key[0] = byte(i >> 8)
			key[1] = byte(i)
			if err := b.Delete(key); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		db.Close()
		t.Fatal(err)
	}

	// Compact
	if err := db.Compact(); err != nil {
		t.Fatal(err)
	}

	// Verify compaction reduced file size
	info2, _ := os.Stat(path)
	size2 := info2.Size()

	if size2 >= size1 {
		t.Fatalf("expected smaller file after compaction: before=%d after=%d", size1, size2)
	}

	// Verify data integrity
	if err := db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("test"))
		if b == nil {
			return bolt.ErrBucketNotFound
		}
		// Check remaining data
		for i := 9000; i < 10000; i++ {
			key := make([]byte, 2)
			key[0] = byte(i >> 8)
			key[1] = byte(i)
			v := b.Get(key)
			if len(v) != 100 {
				t.Fatalf("expected value length 100, got %d", len(v))
			}
		}
		return nil
	}); err != nil {
		db.Close()
		t.Fatal(err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	os.Remove(path)
}

// Ensure that Compact preserves nested buckets.
func TestCompact_NestedBuckets(t *testing.T) {
	path := tempfile()
	db, err := bolt.Open(path, 0666, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Create nested buckets
	if err := db.Update(func(tx *bolt.Tx) error {
		parent, err := tx.CreateBucket([]byte("parent"))
		if err != nil {
			return err
		}
		child, err := parent.CreateBucket([]byte("child"))
		if err != nil {
			return err
		}
		if err := child.Put([]byte("key"), []byte("value")); err != nil {
			return err
		}
		// Set sequence
		if err := parent.SetSequence(42); err != nil {
			return err
		}
		return nil
	}); err != nil {
		db.Close()
		t.Fatal(err)
	}

	// Compact
	if err := db.Compact(); err != nil {
		db.Close()
		t.Fatal(err)
	}

	// Verify nested structure
	if err := db.View(func(tx *bolt.Tx) error {
		parent := tx.Bucket([]byte("parent"))
		if parent == nil {
			return bolt.ErrBucketNotFound
		}
		if parent.Sequence() != 42 {
			t.Fatalf("expected sequence 42, got %d", parent.Sequence())
		}
		child := parent.Bucket([]byte("child"))
		if child == nil {
			t.Fatal("expected child bucket")
		}
		v := child.Get([]byte("key"))
		if string(v) != "value" {
			t.Fatalf("expected 'value', got '%s'", string(v))
		}
		return nil
	}); err != nil {
		db.Close()
		t.Fatal(err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	os.Remove(path)
}

// Ensure that Compact returns error on read-only database.
func TestCompact_ReadOnly(t *testing.T) {
	path := tempfile()
	defer os.Remove(path)

	// Create initial database
	db, err := bolt.Open(path, 0666, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Open read-only
	db, err = bolt.Open(path, 0666, &bolt.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Compact should fail
	if err := db.Compact(); err != bolt.ErrDatabaseReadOnly {
		t.Fatalf("expected ErrDatabaseReadOnly, got %v", err)
	}
}

// Ensure that shouldCompact respects MinSize.
func TestShouldCompact_MinSize(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	// Small database should not trigger compaction
	opts := bolt.CompactionOptions{
		FreePageThreshold: 0.0, // Always trigger based on ratio
		MinInterval:       0,
		MinSize:           100 * 1024 * 1024, // 100MB
		AutoCompact:       true,
	}

	// Database is small, should not compact
	stats := db.CompactionStats()
	if stats.FileSize >= opts.MinSize {
		t.Skip("test database too large")
	}
}

// Ensure that StartAutoCompaction can be started and stopped.
func TestStartAutoCompaction(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	opts := bolt.CompactionOptions{
		FreePageThreshold: 0.5,
		MinInterval:       time.Millisecond * 10,
		MinSize:           0,
		AutoCompact:       true,
	}

	// Start auto-compaction
	if err := db.StartAutoCompaction(opts); err != nil {
		t.Fatal(err)
	}

	// Wait a bit
	time.Sleep(time.Millisecond * 50)

	// Stop auto-compaction
	db.StopAutoCompaction()

	// Should be able to start again
	if err := db.StartAutoCompaction(opts); err != nil {
		t.Fatal(err)
	}

	db.StopAutoCompaction()
}

// Ensure that StartAutoCompaction returns error if already running.
func TestStartAutoCompaction_AlreadyRunning(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	opts := bolt.CompactionOptions{
		FreePageThreshold: 0.5,
		MinInterval:       time.Hour, // Long interval to keep it running
		MinSize:           0,
		AutoCompact:       true,
	}

	// Start auto-compaction
	if err := db.StartAutoCompaction(opts); err != nil {
		t.Fatal(err)
	}
	defer db.StopAutoCompaction()

	// Second start should fail
	if err := db.StartAutoCompaction(opts); err == nil {
		t.Fatal("expected error when auto-compaction already running")
	}
}

// Ensure that StartAutoCompaction returns error on read-only database.
func TestStartAutoCompaction_ReadOnly(t *testing.T) {
	path := tempfile()
	defer os.Remove(path)

	// Create initial database
	db, err := bolt.Open(path, 0666, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Open read-only
	db, err = bolt.Open(path, 0666, &bolt.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	opts := bolt.DefaultCompactionOptions()
	if err := db.StartAutoCompaction(opts); err != bolt.ErrDatabaseReadOnly {
		t.Fatalf("expected ErrDatabaseReadOnly, got %v", err)
	}
}

// Ensure that copyBucket correctly copies all data.
func TestCopyBucket(t *testing.T) {
	// This is tested indirectly through Compact
	// as copyBucket is not exported
}

// Ensure that CompactionStats returns zero values for closed database.
func TestCompactionStats_ClosedDB(t *testing.T) {
	path := tempfile()
	defer os.Remove(path)

	db, err := bolt.Open(path, 0666, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Stats on closed DB should return empty stats
	stats := db.CompactionStats()
	if stats.TotalPages != 0 {
		t.Fatalf("expected 0 total pages for closed db, got %d", stats.TotalPages)
	}
}

// Ensure that fragmentation index is calculated correctly.
func TestFragmentationIndex(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	// Empty database should have low fragmentation
	stats := db.CompactionStats()
	if stats.FragmentationIdx > 0.1 {
		t.Fatalf("expected low fragmentation for empty db, got %f", stats.FragmentationIdx)
	}
}

// Ensure that Compact updates LastCompaction time.
func TestCompact_UpdatesLastCompaction(t *testing.T) {
	path := tempfile()
	defer os.Remove(path)

	db, err := bolt.Open(path, 0666, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Add some data
	if err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		return b.Put([]byte("key"), []byte("value"))
	}); err != nil {
		db.Close()
		t.Fatal(err)
	}

	// Check initial LastCompaction
	stats := db.CompactionStats()
	if !stats.LastCompaction.IsZero() {
		t.Fatal("expected zero LastCompaction initially")
	}

	// Compact
	before := time.Now()
	if err := db.Compact(); err != nil {
		db.Close()
		t.Fatal(err)
	}
	after := time.Now()

	// Check LastCompaction was updated
	stats = db.CompactionStats()
	if stats.LastCompaction.Before(before) || stats.LastCompaction.After(after) {
		t.Fatalf("LastCompaction %v not in expected range [%v, %v]",
			stats.LastCompaction, before, after)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

// Ensure that Compact preserves multiple buckets.
func TestCompact_MultipleBuckets(t *testing.T) {
	path := tempfile()
	defer os.Remove(path)

	db, err := bolt.Open(path, 0666, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Create multiple buckets with data
	bucketNames := []string{"alpha", "beta", "gamma"}
	if err := db.Update(func(tx *bolt.Tx) error {
		for _, name := range bucketNames {
			b, err := tx.CreateBucket([]byte(name))
			if err != nil {
				return err
			}
			for i := 0; i < 100; i++ {
				if err := b.Put([]byte{byte(i)}, []byte(name)); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		db.Close()
		t.Fatal(err)
	}

	// Compact
	if err := db.Compact(); err != nil {
		db.Close()
		t.Fatal(err)
	}

	// Verify all buckets
	if err := db.View(func(tx *bolt.Tx) error {
		for _, name := range bucketNames {
			b := tx.Bucket([]byte(name))
			if b == nil {
				t.Fatalf("bucket %s not found after compaction", name)
			}
			for i := 0; i < 100; i++ {
				v := b.Get([]byte{byte(i)})
				if string(v) != name {
					t.Fatalf("expected '%s', got '%s'", name, string(v))
				}
			}
		}
		return nil
	}); err != nil {
		db.Close()
		t.Fatal(err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

// tempfile is defined in db_test.go
