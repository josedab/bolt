# Extending and Integrating Bolt

**Series:** Understanding Bolt
**Post:** 4 of 6
**Reading Time:** 11 minutes
**Commit SHA:** [fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5](https://github.com/boltdb/bolt/tree/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5)

---

## What You'll Learn

- Building secondary indexes with nested buckets
- Auto-incrementing IDs with sequences
- Database backup and migration
- Integration patterns for web services

---

## Introduction

Bolt provides a minimal API by design, which means many features you might expect from a database—like secondary indexes, auto-increment IDs, or full-text search—need to be built yourself. The good news is that Bolt's primitives make these patterns straightforward to implement.

---

## Secondary Indexes

Bolt only supports primary key lookups. To query by other fields, you need secondary indexes.

### Pattern: Index Buckets

```go
// Structure:
// users/
//   1 → {name: "Alice", email: "alice@example.com"}
//   2 → {name: "Bob", email: "bob@example.com"}
// users_by_email/
//   alice@example.com → 1
//   bob@example.com → 2

func createUser(db *bolt.DB, user User) error {
    return db.Update(func(tx *bolt.Tx) error {
        users := tx.Bucket([]byte("users"))
        index := tx.Bucket([]byte("users_by_email"))

        // Generate ID
        id, _ := users.NextSequence()
        user.ID = id

        // Serialize and store
        data, _ := json.Marshal(user)
        if err := users.Put(itob(id), data); err != nil {
            return err
        }

        // Update index
        return index.Put([]byte(user.Email), itob(id))
    })
}

func getUserByEmail(db *bolt.DB, email string) (*User, error) {
    var user User
    err := db.View(func(tx *bolt.Tx) error {
        index := tx.Bucket([]byte("users_by_email"))
        users := tx.Bucket([]byte("users"))

        // Lookup ID from index
        id := index.Get([]byte(email))
        if id == nil {
            return ErrNotFound
        }

        // Get user data
        data := users.Get(id)
        return json.Unmarshal(data, &user)
    })
    return &user, err
}

// Helper: uint64 to bytes
func itob(v uint64) []byte {
    b := make([]byte, 8)
    binary.BigEndian.PutUint64(b, v)
    return b
}
```

### Maintaining Index Consistency

Always update indexes in the same transaction as the primary data:

```go
func updateUser(db *bolt.DB, user User) error {
    return db.Update(func(tx *bolt.Tx) error {
        users := tx.Bucket([]byte("users"))
        index := tx.Bucket([]byte("users_by_email"))

        // Get old user for index cleanup
        oldData := users.Get(itob(user.ID))
        var oldUser User
        json.Unmarshal(oldData, &oldUser)

        // Remove old index entry if email changed
        if oldUser.Email != user.Email {
            index.Delete([]byte(oldUser.Email))
            index.Put([]byte(user.Email), itob(user.ID))
        }

        // Update user
        data, _ := json.Marshal(user)
        return users.Put(itob(user.ID), data)
    })
}
```

---

## Auto-Incrementing IDs

Bolt provides sequences on buckets for ID generation.

### Using NextSequence

```go
// bucket.go:361
func (b *Bucket) NextSequence() (uint64, error) {
    if !b.Writable() {
        return 0, ErrTxNotWritable
    }

    // Materialize root node
    if b.rootNode == nil {
        _ = b.node(b.root, nil)
    }

    b.bucket.sequence++
    return b.bucket.sequence, nil
}
```

Usage:

```go
err := db.Update(func(tx *bolt.Tx) error {
    bucket, _ := tx.CreateBucketIfNotExists([]byte("users"))

    // Get next ID
    id, err := bucket.NextSequence()
    if err != nil {
        return err
    }

    // Use ID as key
    key := make([]byte, 8)
    binary.BigEndian.PutUint64(key, id)

    return bucket.Put(key, userData)
})
```

### Custom ID Generation

For more control, manage your own counter:

```go
func nextID(bucket *bolt.Bucket) (uint64, error) {
    key := []byte("_next_id")

    // Get current value
    var id uint64
    if v := bucket.Get(key); v != nil {
        id = binary.BigEndian.Uint64(v)
    }

    // Increment
    id++

    // Store new value
    b := make([]byte, 8)
    binary.BigEndian.PutUint64(b, id)
    if err := bucket.Put(key, b); err != nil {
        return 0, err
    }

    return id, nil
}
```

---

## Database Backup

Bolt provides built-in backup functionality.

### Hot Backup with WriteTo

```go
// tx.go:302
func (tx *Tx) WriteTo(w io.Writer) (n int64, err error) {
    // Open file for reading
    f, _ := os.OpenFile(tx.db.path, os.O_RDONLY|tx.WriteFlag, 0)
    defer f.Close()

    // Write meta pages
    buf := make([]byte, tx.db.pageSize)
    // ... write meta0 and meta1

    // Copy data pages
    wn, err := io.CopyN(w, f, tx.Size()-int64(tx.db.pageSize*2))

    return n + wn, err
}
```

Usage:

```go
func backupToFile(db *bolt.DB, path string) error {
    return db.View(func(tx *bolt.Tx) error {
        f, err := os.Create(path)
        if err != nil {
            return err
        }
        defer f.Close()

        _, err = tx.WriteTo(f)
        return err
    })
}

// Backup to HTTP response
func backupHandler(w http.ResponseWriter, r *http.Request) {
    w.Header().Set("Content-Type", "application/octet-stream")
    w.Header().Set("Content-Disposition", `attachment; filename="backup.db"`)

    db.View(func(tx *bolt.Tx) error {
        w.Header().Set("Content-Length", strconv.Itoa(int(tx.Size())))
        _, err := tx.WriteTo(w)
        return err
    })
}
```

### Compaction

Over time, databases can become fragmented. The CLI provides compaction:

```bash
bolt compact -o new.db old.db
```

Programmatically:

```go
func compactDatabase(srcPath, dstPath string) error {
    // Open source
    src, _ := bolt.Open(srcPath, 0600, &bolt.Options{ReadOnly: true})
    defer src.Close()

    // Create destination
    dst, _ := bolt.Open(dstPath, 0600, nil)
    defer dst.Close()

    // Copy all data
    return src.View(func(srcTx *bolt.Tx) error {
        return srcTx.ForEach(func(name []byte, srcBucket *bolt.Bucket) error {
            return dst.Update(func(dstTx *bolt.Tx) error {
                dstBucket, _ := dstTx.CreateBucket(name)
                return copyBucket(srcBucket, dstBucket)
            })
        })
    })
}

func copyBucket(src, dst *bolt.Bucket) error {
    return src.ForEach(func(k, v []byte) error {
        if v == nil {
            // Nested bucket
            srcChild := src.Bucket(k)
            dstChild, _ := dst.CreateBucket(k)
            return copyBucket(srcChild, dstChild)
        }
        return dst.Put(k, v)
    })
}
```

---

## Web Service Integration

### Pattern: Repository Layer

Wrap Bolt in a repository for clean separation:

```go
type UserRepository struct {
    db *bolt.DB
}

func NewUserRepository(path string) (*UserRepository, error) {
    db, err := bolt.Open(path, 0600, nil)
    if err != nil {
        return nil, err
    }

    // Initialize buckets
    err = db.Update(func(tx *bolt.Tx) error {
        _, err := tx.CreateBucketIfNotExists([]byte("users"))
        return err
    })

    return &UserRepository{db: db}, err
}

func (r *UserRepository) Close() error {
    return r.db.Close()
}

func (r *UserRepository) Create(user *User) error {
    return r.db.Update(func(tx *bolt.Tx) error {
        bucket := tx.Bucket([]byte("users"))
        id, _ := bucket.NextSequence()
        user.ID = id

        data, _ := json.Marshal(user)
        return bucket.Put(itob(id), data)
    })
}

func (r *UserRepository) GetByID(id uint64) (*User, error) {
    var user User
    err := r.db.View(func(tx *bolt.Tx) error {
        bucket := tx.Bucket([]byte("users"))
        data := bucket.Get(itob(id))
        if data == nil {
            return ErrNotFound
        }
        return json.Unmarshal(data, &user)
    })
    return &user, err
}
```

### Pattern: Request-Scoped Transactions

For complex operations, pass transactions through context:

```go
type contextKey string
const txKey contextKey = "bolt.Tx"

func WithTransaction(db *bolt.DB, writable bool) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            if writable {
                db.Update(func(tx *bolt.Tx) error {
                    ctx := context.WithValue(r.Context(), txKey, tx)
                    next.ServeHTTP(w, r.WithContext(ctx))
                    return nil
                })
            } else {
                db.View(func(tx *bolt.Tx) error {
                    ctx := context.WithValue(r.Context(), txKey, tx)
                    next.ServeHTTP(w, r.WithContext(ctx))
                    return nil
                })
            }
        })
    }
}

func GetTx(ctx context.Context) *bolt.Tx {
    return ctx.Value(txKey).(*bolt.Tx)
}
```

---

## Time-Series Data

### Pattern: Time-Bucketed Keys

```go
// Structure:
// metrics/
//   2024-01-01/
//     1704067200:cpu → 45.2
//     1704067260:cpu → 47.1
//   2024-01-02/
//     ...

func recordMetric(db *bolt.DB, name string, value float64) error {
    now := time.Now()

    return db.Update(func(tx *bolt.Tx) error {
        // Get or create day bucket
        metrics := tx.Bucket([]byte("metrics"))
        dayKey := now.Format("2006-01-02")
        day, err := metrics.CreateBucketIfNotExists([]byte(dayKey))
        if err != nil {
            return err
        }

        // Create key with timestamp
        key := fmt.Sprintf("%d:%s", now.Unix(), name)
        valueBytes := make([]byte, 8)
        binary.BigEndian.PutUint64(valueBytes, math.Float64bits(value))

        return day.Put([]byte(key), valueBytes)
    })
}

func queryMetrics(db *bolt.DB, start, end time.Time) ([]Metric, error) {
    var metrics []Metric

    err := db.View(func(tx *bolt.Tx) error {
        bucket := tx.Bucket([]byte("metrics"))

        // Iterate day buckets in range
        for t := start; !t.After(end); t = t.AddDate(0, 0, 1) {
            dayKey := t.Format("2006-01-02")
            day := bucket.Bucket([]byte(dayKey))
            if day == nil {
                continue
            }

            day.ForEach(func(k, v []byte) error {
                // Parse and collect metrics
                metrics = append(metrics, parseMetric(k, v))
                return nil
            })
        }

        return nil
    })

    return metrics, err
}
```

---

## Event Sourcing

### Pattern: Append-Only Log

```go
// events/
//   00000001 → {type: "UserCreated", ...}
//   00000002 → {type: "UserUpdated", ...}

type EventStore struct {
    db *bolt.DB
}

func (s *EventStore) Append(event Event) error {
    return s.db.Update(func(tx *bolt.Tx) error {
        bucket := tx.Bucket([]byte("events"))

        // Get next sequence number
        seq, _ := bucket.NextSequence()

        // Serialize event
        event.Sequence = seq
        event.Timestamp = time.Now()
        data, _ := json.Marshal(event)

        // Store with zero-padded key for sorting
        key := fmt.Sprintf("%020d", seq)
        return bucket.Put([]byte(key), data)
    })
}

func (s *EventStore) Since(seq uint64) ([]Event, error) {
    var events []Event

    err := s.db.View(func(tx *bolt.Tx) error {
        bucket := tx.Bucket([]byte("events"))
        cursor := bucket.Cursor()

        // Seek to starting sequence
        startKey := fmt.Sprintf("%020d", seq)
        for k, v := cursor.Seek([]byte(startKey)); k != nil; k, v = cursor.Next() {
            var event Event
            json.Unmarshal(v, &event)
            events = append(events, event)
        }

        return nil
    })

    return events, err
}
```

---

## Commit Handlers

Bolt supports post-commit callbacks:

```go
// tx.go:136
func (tx *Tx) OnCommit(fn func()) {
    tx.commitHandlers = append(tx.commitHandlers, fn)
}
```

Usage for cache invalidation:

```go
func updateUser(db *bolt.DB, cache *Cache, user User) error {
    return db.Update(func(tx *bolt.Tx) error {
        bucket := tx.Bucket([]byte("users"))

        data, _ := json.Marshal(user)
        if err := bucket.Put(itob(user.ID), data); err != nil {
            return err
        }

        // Invalidate cache after commit
        tx.OnCommit(func() {
            cache.Delete(fmt.Sprintf("user:%d", user.ID))
        })

        return nil
    })
}
```

---

## Statistics and Monitoring

### Database Statistics

```go
stats := db.Stats()

fmt.Printf("Free pages: %d\n", stats.FreePageN)
fmt.Printf("Pending pages: %d\n", stats.PendingPageN)
fmt.Printf("Total transactions: %d\n", stats.TxN)
fmt.Printf("Open read transactions: %d\n", stats.OpenTxN)
```

### Bucket Statistics

```go
err := db.View(func(tx *bolt.Tx) error {
    bucket := tx.Bucket([]byte("users"))
    stats := bucket.Stats()

    fmt.Printf("Keys: %d\n", stats.KeyN)
    fmt.Printf("Depth: %d\n", stats.Depth)
    fmt.Printf("Branch pages: %d\n", stats.BranchPageN)
    fmt.Printf("Leaf pages: %d\n", stats.LeafPageN)
    fmt.Printf("Inline buckets: %d\n", stats.InlineBucketN)

    return nil
})
```

### Exposing Metrics

```go
func metricsHandler(db *bolt.DB) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        stats := db.Stats()

        fmt.Fprintf(w, "bolt_free_pages %d\n", stats.FreePageN)
        fmt.Fprintf(w, "bolt_pending_pages %d\n", stats.PendingPageN)
        fmt.Fprintf(w, "bolt_transactions_total %d\n", stats.TxN)
        fmt.Fprintf(w, "bolt_open_read_transactions %d\n", stats.OpenTxN)
        fmt.Fprintf(w, "bolt_page_writes_total %d\n", stats.TxStats.Write)
    }
}
```

---

## Key Takeaways

1. **Build secondary indexes** in the same transaction as primary data
2. **Use sequences** for auto-incrementing IDs
3. **WriteTo enables hot backups** without locking
4. **Compact periodically** to reclaim space
5. **Wrap Bolt in repositories** for clean code
6. **Design keys for your access patterns** (time-series, prefixes)
7. **Use OnCommit** for cache invalidation

---

*Next: Performance Analysis and Optimization →*
