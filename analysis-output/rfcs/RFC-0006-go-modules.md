# RFC-0006: Go Modules Migration

**Status:** Draft
**Author:** Codebase Analysis Team
**Created:** November 19, 2025
**Effort:** 1 week
**Category:** Strategic

---

## Summary

Migrate Bolt from GOPATH-based builds to Go modules for modern toolchain compatibility and better dependency management.

---

## Motivation

Bolt predates Go modules and uses import path `github.com/boltdb/bolt`. This causes:

1. **Tooling issues**: `go get` without GOPATH setup fails
2. **Version ambiguity**: No semantic versioning
3. **User confusion**: Different from modern Go projects

### Current State

```go
// Current import
import "github.com/boltdb/bolt"

// Requires GOPATH or vendor
```

### Desired State

```go
// With modules
import "github.com/boltdb/bolt/v2"

// Simple installation
// go get github.com/boltdb/bolt/v2
```

---

## Detailed Design

### go.mod File

```go
module github.com/boltdb/bolt/v2

go 1.21

// No external dependencies
```

### Version Strategy

Since this is a significant change, use v2:
- Signals breaking change (import path)
- Allows v1 to remain available
- Follows Go modules versioning

### Directory Structure

Option A: Major version subdirectory
```
bolt/
  v2/
    go.mod
    db.go
    ...
```

Option B: Major version in module path only
```
bolt/
  go.mod  // module github.com/boltdb/bolt/v2
  db.go
  ...
```

**Recommendation**: Option B (simpler, bbolt approach)

### Migration Steps

1. **Add go.mod**
```bash
go mod init github.com/boltdb/bolt/v2
```

2. **Update internal imports** (none needed - single package)

3. **Tag release**
```bash
git tag v2.0.0
git push origin v2.0.0
```

4. **Update documentation**
```go
// Old
import "github.com/boltdb/bolt"

// New
import bolt "github.com/boltdb/bolt/v2"
```

---

## Example Usage

### Installation

```bash
go get github.com/boltdb/bolt/v2
```

### Import

```go
package main

import (
    bolt "github.com/boltdb/bolt/v2"
)

func main() {
    db, _ := bolt.Open("my.db", 0600, nil)
    defer db.Close()
}
```

### go.mod

```go
module myproject

go 1.21

require github.com/boltdb/bolt/v2 v2.0.0
```

---

## Implementation Plan

### Day 1-2: Setup
1. Create go.mod
2. Verify all tests pass
3. Update CI configuration

### Day 3-4: Documentation
4. Update README
5. Update godoc
6. Create migration guide

### Day 5: Release
7. Tag v2.0.0
8. Announce release
9. Update pkg.go.dev

---

## Backwards Compatibility

**Breaking change for import path.**

Migration path:
```go
// Before
import "github.com/boltdb/bolt"

// After
import bolt "github.com/boltdb/bolt/v2"
```

Database file format is unchanged - full compatibility.

### Supporting Both Versions

v1 remains available at original import path for existing users.

---

## Alternatives Considered

### Alternative 1: Keep v1 Import Path

**Rejected**: Confuses versioning, defeats purpose of modules.

### Alternative 2: New Repository

**Rejected**: Loses history, splits community.

---

## Open Questions

1. **Minimum Go version?**
   - Recommendation: Go 1.21 (current stable)

2. **Should we add vanity import path?**
   - Recommendation: No, keep github.com path

---

## Success Criteria

- [ ] `go get github.com/boltdb/bolt/v2` works
- [ ] All tests pass
- [ ] Documentation updated
- [ ] pkg.go.dev shows new version

---

## References

- [Go Modules Reference](https://go.dev/ref/mod)
- [Semantic Import Versioning](https://research.swtch.com/vgo-import)
- bbolt module: [go.etcd.io/bbolt](https://github.com/etcd-io/bbolt)
