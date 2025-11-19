# RFC Prioritization Matrix

**Analysis Date:** November 19, 2025
**Commit SHA:** fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5

---

## Overview

This document provides a prioritized view of all proposed improvements based on effort and impact analysis.

---

## Prioritization Grid

```
                    IMPACT
         Low         Medium        High
       ┌─────────┬─────────┬─────────┐
High   │         │         │ RFC-0007│
       │         │         │ RFC-0008│
E      ├─────────┼─────────┼─────────┤
F      │         │ RFC-0006│ RFC-0004│
F      │         │         │ RFC-0005│
O      ├─────────┼─────────┼─────────┤
R      │         │ RFC-0002│ RFC-0001│
T      │         │ RFC-0003│         │
Low    └─────────┴─────────┴─────────┘
```

---

## Quick Wins (<1 week effort)

These improvements deliver immediate value with minimal effort.

| RFC | Title | Effort | Impact | Priority |
|-----|-------|--------|--------|----------|
| RFC-0001 | Observability Metrics Export | 3 days | High | P1 |
| RFC-0002 | Read-Only Transaction Pooling | 2 days | Medium | P2 |
| RFC-0003 | Context Cancellation Support | 3 days | Medium | P2 |

---

## Strategic Improvements (2-4 weeks)

These require moderate effort but provide significant improvements.

| RFC | Title | Effort | Impact | Priority |
|-----|-------|--------|--------|----------|
| RFC-0004 | Write Batching Optimization | 2 weeks | High | P1 |
| RFC-0005 | Compaction Scheduling | 2 weeks | High | P2 |
| RFC-0006 | Go Modules Migration | 1 week | Medium | P2 |

---

## Long-term Initiatives (>1 month)

Major architectural changes requiring careful planning.

| RFC | Title | Effort | Impact | Priority |
|-----|-------|--------|--------|----------|
| RFC-0007 | Hash-Map Freelist | 6 weeks | High | P2 |
| RFC-0008 | Parallel Page Writing | 8 weeks | High | P3 |

---

## Recommended Implementation Order

### Phase 1: Foundation (Weeks 1-2)
1. **RFC-0001**: Metrics export - enables monitoring
2. **RFC-0003**: Context support - enables cancellation
3. **RFC-0006**: Go modules - modernize build

### Phase 2: Performance (Weeks 3-6)
4. **RFC-0004**: Write batching - improve throughput
5. **RFC-0002**: Transaction pooling - reduce overhead
6. **RFC-0005**: Compaction scheduling - maintain performance

### Phase 3: Architecture (Weeks 7+)
7. **RFC-0007**: Hash-map freelist - scalability
8. **RFC-0008**: Parallel writes - advanced optimization

---

## Impact/Effort Analysis

### High Impact, Low Effort (Do First)
- **RFC-0001**: Metrics are essential for production operation

### High Impact, High Effort (Plan Carefully)
- **RFC-0004**: Write batching has significant throughput benefits
- **RFC-0007**: Freelist optimization helps large databases

### Medium Impact, Low Effort (Quick Improvements)
- **RFC-0002**: Transaction pooling reduces allocation
- **RFC-0003**: Context support is expected in modern Go

### Low Impact, High Effort (Deprioritize)
- None identified

---

## Dependencies

```
RFC-0001 (Metrics) ─────────────────────────────────┐
                                                     │
RFC-0003 (Context) ──┬── RFC-0004 (Write Batching) ─┤
                     │                               │
                     └── RFC-0005 (Compaction) ──────┤
                                                     │
RFC-0006 (Go Modules) ──────────────────────────────┤
                                                     │
RFC-0002 (Tx Pooling) ──────────────────────────────┤
                                                     │
RFC-0007 (Freelist) ── RFC-0008 (Parallel Writes) ──┘
```

---

## Resource Requirements

| Phase | Duration | Developers | Skills Required |
|-------|----------|------------|-----------------|
| 1 | 2 weeks | 1 | Go, observability |
| 2 | 4 weeks | 1-2 | Go, performance |
| 3 | 6+ weeks | 2 | Go, systems, B+trees |

---

## Risk Assessment

### Low Risk
- RFC-0001, RFC-0002, RFC-0003, RFC-0006

### Medium Risk
- RFC-0004, RFC-0005 (behavior changes)

### High Risk
- RFC-0007, RFC-0008 (core algorithm changes)

---

## Success Metrics

| RFC | Success Criteria |
|-----|------------------|
| RFC-0001 | Metrics visible in Prometheus/Grafana |
| RFC-0002 | 50% reduction in read transaction overhead |
| RFC-0003 | All public methods accept context |
| RFC-0004 | 10x write throughput for concurrent callers |
| RFC-0005 | Zero manual compaction needed |
| RFC-0006 | go get works, no GOPATH required |
| RFC-0007 | O(1) freelist operations |
| RFC-0008 | 2x write throughput on SSD |

---

## Stakeholder Approval Required

| RFC | Technical Review | Breaking Change Review | Release Management |
|-----|------------------|------------------------|-------------------|
| RFC-0001 | Yes | No | No |
| RFC-0002 | Yes | No | No |
| RFC-0003 | Yes | Yes (API change) | Yes |
| RFC-0004 | Yes | No | No |
| RFC-0005 | Yes | No | No |
| RFC-0006 | Yes | Yes (import paths) | Yes |
| RFC-0007 | Yes | No | Yes |
| RFC-0008 | Yes | No | Yes |

---

*This matrix should be reviewed and updated as RFCs progress through implementation.*
