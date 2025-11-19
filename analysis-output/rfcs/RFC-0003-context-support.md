# RFC-0003: Context Cancellation Support

**Status:** Draft
**Author:** Codebase Analysis Team
**Created:** November 19, 2025
**Effort:** 3 dev-days
**Category:** Quick Win

---

## Summary

Add context.Context support to Bolt's public API methods to enable cancellation and timeout propagation.

---

## Motivation

Modern Go APIs use context.Context for:
1. **Request cancellation**: Stop work when client disconnects
2. **Timeouts**: Bound operation duration
3. **Tracing**: Propagate trace IDs

Bolt's current API doesn't support context:

```go
// Current: No way to cancel
db.View(func(tx *bolt.Tx) error {
    // Long-running operation can't be cancelled
    return processAllData(tx)
})
```

### Use Cases

1. **HTTP handlers**: Cancel database work when client disconnects
2. **Graceful shutdown**: Stop long transactions on SIGTERM
3. **Timeouts**: Prevent runaway transactions

---

## Detailed Design

### New Context-Aware Methods

```go
// New methods with context
func (db *DB) ViewContext(ctx context.Context, fn func(*Tx) error) error
func (db *DB) UpdateContext(ctx context.Context, fn func(*Tx) error) error
func (db *DB) BeginContext(ctx context.Context, writable bool) (*Tx, error)

// Transaction context access
func (tx *Tx) Context() context.Context
```

### Implementation: ViewContext

```go
func (db *DB) ViewContext(ctx context.Context, fn func(*Tx) error) error {
    // Check context before starting
    select {
    case <-ctx.Done():
        return ctx.Err()
    default:
    }

    t, err := db.Begin(false)
    if err != nil {
        return err
    }

    // Store context in transaction
    t.ctx = ctx

    defer func() {
        if t.db != nil {
            t.rollback()
        }
    }()

    t.managed = true

    // Run function with context checking
    errCh := make(chan error, 1)
    go func() {
        errCh <- fn(t)
    }()

    select {
    case err := <-errCh:
        t.managed = false
        if err != nil {
            _ = t.Rollback()
            return err
        }
        return t.Rollback()
    case <-ctx.Done():
        t.managed = false
        _ = t.Rollback()
        return ctx.Err()
    }
}
```

### Implementation: UpdateContext

```go
func (db *DB) UpdateContext(ctx context.Context, fn func(*Tx) error) error {
    select {
    case <-ctx.Done():
        return ctx.Err()
    default:
    }

    t, err := db.Begin(true)
    if err != nil {
        return err
    }

    t.ctx = ctx

    defer func() {
        if t.db != nil {
            t.rollback()
        }
    }()

    t.managed = true
    err = fn(t)
    t.managed = false

    if err != nil {
        _ = t.Rollback()
        return err
    }

    // Check context before commit
    select {
    case <-ctx.Done():
        _ = t.Rollback()
        return ctx.Err()
    default:
    }

    return t.Commit()
}
```

### Transaction Changes

```go
type Tx struct {
    // ... existing fields
    ctx context.Context
}

func (tx *Tx) Context() context.Context {
    if tx.ctx == nil {
        return context.Background()
    }
    return tx.ctx
}
```

---

## Example Usage

```go
// HTTP handler with timeout
func handler(w http.ResponseWriter, r *http.Request) {
    ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
    defer cancel()

    err := db.ViewContext(ctx, func(tx *bolt.Tx) error {
        // This will be cancelled if client disconnects
        // or timeout expires
        return processRequest(tx)
    })

    if err == context.Canceled {
        // Client disconnected
        return
    }
    if err == context.DeadlineExceeded {
        http.Error(w, "timeout", 504)
        return
    }
    // ...
}

// Graceful shutdown
func shutdown(db *bolt.DB) {
    ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
    defer cancel()

    // Final cleanup with timeout
    db.UpdateContext(ctx, func(tx *bolt.Tx) error {
        return finalCleanup(tx)
    })
}
```

---

## Implementation Plan

### Phase 1: Core API (Day 1)
1. Add context field to Tx
2. Implement ViewContext
3. Implement UpdateContext

### Phase 2: Integration (Day 2)
4. Implement BeginContext
5. Add Context() accessor
6. Check context in long operations

### Phase 3: Testing (Day 3)
7. Unit tests for cancellation
8. Integration tests for timeout
9. Documentation

---

## Backwards Compatibility

Existing methods (`View`, `Update`, `Begin`) remain unchanged. New `*Context` methods are added alongside.

---

## Alternatives Considered

### Alternative 1: Add Context to Existing Methods

**Rejected**: Would break all existing code.

### Alternative 2: Context Only on Begin

**Rejected**: Less convenient than wrapped methods.

---

## Open Questions

1. **Check context during iteration?**
   - Recommendation: Yes, in ForEach and cursor operations

2. **Propagate to child operations?**
   - Recommendation: Store in Tx, access via Context()

---

## Success Criteria

- [ ] ViewContext cancels on context cancellation
- [ ] UpdateContext rolls back on cancellation
- [ ] No race conditions
- [ ] Documentation with examples

---

## References

- Go context package
- Current View implementation: [`db.go:608`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/db.go#L608)
