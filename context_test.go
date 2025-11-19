package bolt_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/boltdb/bolt"
)

// Ensure ViewContext returns context.Canceled when context is cancelled before starting.
func TestViewContext_CancelledBeforeStart(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	err := db.ViewContext(ctx, func(tx *bolt.Tx) error {
		t.Fatal("function should not be called")
		return nil
	})

	if err != context.Canceled {
		t.Fatalf("expected context.Canceled, got: %v", err)
	}
}

// Ensure ViewContext returns context.DeadlineExceeded when timeout expires before starting.
func TestViewContext_TimeoutBeforeStart(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()

	err := db.ViewContext(ctx, func(tx *bolt.Tx) error {
		t.Fatal("function should not be called")
		return nil
	})

	if err != context.DeadlineExceeded {
		t.Fatalf("expected context.DeadlineExceeded, got: %v", err)
	}
}

// Ensure ViewContext cancels long-running operations.
func TestViewContext_CancelDuringExecution(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	// Create a bucket with some data
	if err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		return b.Put([]byte("key"), []byte("value"))
	}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	done := make(chan struct{})

	go func() {
		defer close(done)
		err := db.ViewContext(ctx, func(tx *bolt.Tx) error {
			close(started)
			// Simulate long-running operation
			time.Sleep(2 * time.Second)
			return nil
		})
		if err != context.Canceled {
			t.Errorf("expected context.Canceled, got: %v", err)
		}
	}()

	// Wait for the function to start, then cancel
	<-started
	time.Sleep(50 * time.Millisecond)
	cancel()

	// Wait for completion with timeout
	select {
	case <-done:
		// Success
	case <-time.After(1 * time.Second):
		t.Fatal("ViewContext did not cancel in time")
	}
}

// Ensure ViewContext returns function errors correctly.
func TestViewContext_FunctionError(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	expectedErr := errors.New("test error")

	err := db.ViewContext(context.Background(), func(tx *bolt.Tx) error {
		return expectedErr
	})

	if err != expectedErr {
		t.Fatalf("expected %v, got: %v", expectedErr, err)
	}
}

// Ensure ViewContext completes successfully.
func TestViewContext_Success(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	// Create a bucket with some data
	if err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		return b.Put([]byte("key"), []byte("value"))
	}); err != nil {
		t.Fatal(err)
	}

	var value []byte
	err := db.ViewContext(context.Background(), func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("test"))
		if b == nil {
			return errors.New("bucket not found")
		}
		value = b.Get([]byte("key"))
		return nil
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if string(value) != "value" {
		t.Fatalf("expected 'value', got: %s", value)
	}
}

// Ensure UpdateContext returns context.Canceled when context is cancelled before starting.
func TestUpdateContext_CancelledBeforeStart(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	err := db.UpdateContext(ctx, func(tx *bolt.Tx) error {
		t.Fatal("function should not be called")
		return nil
	})

	if err != context.Canceled {
		t.Fatalf("expected context.Canceled, got: %v", err)
	}
}

// Ensure UpdateContext rolls back on context cancellation before commit.
func TestUpdateContext_CancelBeforeCommit(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	ctx, cancel := context.WithCancel(context.Background())

	err := db.UpdateContext(ctx, func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		if err := b.Put([]byte("key"), []byte("value")); err != nil {
			return err
		}
		// Cancel context before returning
		cancel()
		return nil
	})

	if err != context.Canceled {
		t.Fatalf("expected context.Canceled, got: %v", err)
	}

	// Verify the transaction was rolled back
	err = db.View(func(tx *bolt.Tx) error {
		if tx.Bucket([]byte("test")) != nil {
			t.Fatal("bucket should not exist - transaction should have been rolled back")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Ensure UpdateContext returns function errors correctly.
func TestUpdateContext_FunctionError(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	expectedErr := errors.New("test error")

	err := db.UpdateContext(context.Background(), func(tx *bolt.Tx) error {
		_, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		return expectedErr
	})

	if err != expectedErr {
		t.Fatalf("expected %v, got: %v", expectedErr, err)
	}

	// Verify the transaction was rolled back
	err = db.View(func(tx *bolt.Tx) error {
		if tx.Bucket([]byte("test")) != nil {
			t.Fatal("bucket should not exist - transaction should have been rolled back")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Ensure UpdateContext completes successfully and commits.
func TestUpdateContext_Success(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	err := db.UpdateContext(context.Background(), func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		return b.Put([]byte("key"), []byte("value"))
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify the data was committed
	err = db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("test"))
		if b == nil {
			t.Fatal("bucket not found")
		}
		if v := b.Get([]byte("key")); string(v) != "value" {
			t.Fatalf("expected 'value', got: %s", v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Ensure BeginContext returns context.Canceled when context is cancelled before starting.
func TestBeginContext_CancelledBeforeStart(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	tx, err := db.BeginContext(ctx, false)
	if err != context.Canceled {
		t.Fatalf("expected context.Canceled, got: %v", err)
	}
	if tx != nil {
		t.Fatal("transaction should be nil")
	}
}

// Ensure BeginContext creates a transaction with context attached.
func TestBeginContext_Success(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	ctx := context.Background()
	tx, err := db.BeginContext(ctx, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer tx.Rollback()

	// Verify context is attached
	if tx.Context() != ctx {
		t.Fatal("context not properly attached to transaction")
	}
}

// Ensure Context() returns the attached context.
func TestTx_Context(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	// Test with regular Begin (should return Background)
	tx, err := db.Begin(false)
	if err != nil {
		t.Fatal(err)
	}
	if tx.Context() != context.Background() {
		t.Fatal("expected context.Background() for regular Begin")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}

	// Test with BeginContext
	ctx := context.WithValue(context.Background(), "key", "value")
	tx, err = db.BeginContext(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if tx.Context() != ctx {
		t.Fatal("context not properly attached")
	}
	if tx.Context().Value("key") != "value" {
		t.Fatal("context value not preserved")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
}

// Ensure ViewContext can handle concurrent access.
func TestViewContext_Concurrent(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	// Create test data
	if err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		for i := 0; i < 100; i++ {
			if err := b.Put(u64tob(uint64(i)), []byte("value")); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 10)

	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := db.ViewContext(context.Background(), func(tx *bolt.Tx) error {
				b := tx.Bucket([]byte("test"))
				if b == nil {
					return errors.New("bucket not found")
				}
				count := 0
				c := b.Cursor()
				for k, _ := c.First(); k != nil; k, _ = c.Next() {
					count++
				}
				if count != 100 {
					return errors.New("incorrect count")
				}
				return nil
			})
			if err != nil {
				errCh <- err
			}
		}()
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Errorf("concurrent error: %v", err)
	}
}

// Ensure ViewContext with timeout works correctly.
func TestViewContext_WithTimeout(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	// Create a bucket with some data
	if err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		return b.Put([]byte("key"), []byte("value"))
	}); err != nil {
		t.Fatal(err)
	}

	// Test with short timeout that should succeed
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var value []byte
	err := db.ViewContext(ctx, func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("test"))
		value = b.Get([]byte("key"))
		return nil
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if string(value) != "value" {
		t.Fatalf("expected 'value', got: %s", value)
	}
}

// Ensure UpdateContext with timeout works correctly.
func TestUpdateContext_WithTimeout(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	// Test with sufficient timeout that should succeed
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := db.UpdateContext(ctx, func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		return b.Put([]byte("key"), []byte("value"))
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify the data was committed
	err = db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("test"))
		if b == nil {
			return errors.New("bucket not found")
		}
		if v := b.Get([]byte("key")); string(v) != "value" {
			t.Fatalf("expected 'value', got: %s", v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Ensure UpdateContext with very short timeout fails.
func TestUpdateContext_TimeoutExpired(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()

	err := db.UpdateContext(ctx, func(tx *bolt.Tx) error {
		t.Fatal("function should not be called")
		return nil
	})

	if err != context.DeadlineExceeded {
		t.Fatalf("expected context.DeadlineExceeded, got: %v", err)
	}
}

// Ensure BeginContext writable returns correct transaction type.
func TestBeginContext_Writable(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	// Test read-only
	tx, err := db.BeginContext(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if tx.Writable() {
		t.Fatal("expected read-only transaction")
	}
	tx.Rollback()

	// Test writable
	tx, err = db.BeginContext(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if !tx.Writable() {
		t.Fatal("expected writable transaction")
	}
	tx.Rollback()
}

// Ensure context access from within transaction works correctly.
func TestTx_ContextAccess(t *testing.T) {
	db := MustOpenDB()
	defer db.MustClose()

	type ctxKey string
	key := ctxKey("request-id")
	ctx := context.WithValue(context.Background(), key, "12345")

	err := db.ViewContext(ctx, func(tx *bolt.Tx) error {
		// Access context from within transaction
		txCtx := tx.Context()
		if txCtx.Value(key) != "12345" {
			t.Fatal("context value not accessible from transaction")
		}
		return nil
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
