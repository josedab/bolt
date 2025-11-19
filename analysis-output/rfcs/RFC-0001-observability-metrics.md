# RFC-0001: Observability Metrics Export

**Status:** Draft
**Author:** Codebase Analysis Team
**Created:** November 19, 2025
**Effort:** 3 dev-days
**Category:** Quick Win

---

## Summary

Add support for exporting Bolt database metrics in Prometheus format and OpenTelemetry, enabling production monitoring and alerting.

---

## Motivation

Bolt currently provides internal statistics via `db.Stats()` and `tx.Stats()`, but these require manual collection and formatting. Production deployments need:

1. **Automated collection**: Metrics should be exportable to monitoring systems
2. **Standard formats**: Prometheus is the industry standard for metrics
3. **Alerting capability**: Enable alerts on key metrics like open transactions
4. **Dashboards**: Visualize database health over time

### Current State

```go
// Current: Manual collection
stats := db.Stats()
log.Printf("free pages: %d", stats.FreePageN)
```

### Desired State

```go
// Desired: Automatic export
import "github.com/boltdb/bolt/metrics"

// Prometheus
http.Handle("/metrics", metrics.PrometheusHandler(db))

// OpenTelemetry
metrics.RegisterOTel(db, meter)
```

---

## Detailed Design

### New Package: `metrics`

Create a new `metrics` subpackage that wraps `bolt.DB`:

```go
package metrics

import (
    "github.com/boltdb/bolt"
    "github.com/prometheus/client_golang/prometheus"
)

// Collector implements prometheus.Collector for Bolt metrics
type Collector struct {
    db *bolt.DB

    // Gauges
    freePages     *prometheus.Desc
    pendingPages  *prometheus.Desc
    openTx        *prometheus.Desc

    // Counters
    totalTx       *prometheus.Desc
    pageWrites    *prometheus.Desc
    pageAllocs    *prometheus.Desc
}

func NewCollector(db *bolt.DB) *Collector {
    return &Collector{
        db: db,
        freePages: prometheus.NewDesc(
            "bolt_freelist_free_pages",
            "Number of free pages in the freelist",
            nil, nil,
        ),
        pendingPages: prometheus.NewDesc(
            "bolt_freelist_pending_pages",
            "Number of pending pages in the freelist",
            nil, nil,
        ),
        openTx: prometheus.NewDesc(
            "bolt_transactions_open",
            "Number of currently open read transactions",
            nil, nil,
        ),
        totalTx: prometheus.NewDesc(
            "bolt_transactions_total",
            "Total number of transactions started",
            nil, nil,
        ),
        pageWrites: prometheus.NewDesc(
            "bolt_page_writes_total",
            "Total number of page writes",
            nil, nil,
        ),
        pageAllocs: prometheus.NewDesc(
            "bolt_page_allocations_total",
            "Total number of page allocations",
            nil, nil,
        ),
    }
}

func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
    ch <- c.freePages
    ch <- c.pendingPages
    ch <- c.openTx
    ch <- c.totalTx
    ch <- c.pageWrites
    ch <- c.pageAllocs
}

func (c *Collector) Collect(ch chan<- prometheus.Metric) {
    stats := c.db.Stats()

    ch <- prometheus.MustNewConstMetric(c.freePages, prometheus.GaugeValue, float64(stats.FreePageN))
    ch <- prometheus.MustNewConstMetric(c.pendingPages, prometheus.GaugeValue, float64(stats.PendingPageN))
    ch <- prometheus.MustNewConstMetric(c.openTx, prometheus.GaugeValue, float64(stats.OpenTxN))
    ch <- prometheus.MustNewConstMetric(c.totalTx, prometheus.CounterValue, float64(stats.TxN))
    ch <- prometheus.MustNewConstMetric(c.pageWrites, prometheus.CounterValue, float64(stats.TxStats.Write))
    ch <- prometheus.MustNewConstMetric(c.pageAllocs, prometheus.CounterValue, float64(stats.TxStats.PageCount))
}
```

### Metrics Exposed

| Metric | Type | Description |
|--------|------|-------------|
| `bolt_freelist_free_pages` | Gauge | Available free pages |
| `bolt_freelist_pending_pages` | Gauge | Pages pending release |
| `bolt_transactions_open` | Gauge | Open read transactions |
| `bolt_transactions_total` | Counter | Total transactions started |
| `bolt_page_writes_total` | Counter | Total page writes |
| `bolt_page_allocations_total` | Counter | Total page allocations |
| `bolt_rebalance_duration_seconds` | Summary | Rebalance operation time |
| `bolt_spill_duration_seconds` | Summary | Spill operation time |
| `bolt_write_duration_seconds` | Summary | Write operation time |

### Integration

```go
import (
    "net/http"
    "github.com/boltdb/bolt"
    "github.com/boltdb/bolt/metrics"
    "github.com/prometheus/client_golang/prometheus"
    "github.com/prometheus/client_golang/prometheus/promhttp"
)

func main() {
    db, _ := bolt.Open("my.db", 0600, nil)
    defer db.Close()

    // Register collector
    collector := metrics.NewCollector(db)
    prometheus.MustRegister(collector)

    // Expose metrics endpoint
    http.Handle("/metrics", promhttp.Handler())
    http.ListenAndServe(":9090", nil)
}
```

---

## Example Usage

### Prometheus Scrape Config

```yaml
scrape_configs:
  - job_name: 'bolt'
    static_configs:
      - targets: ['localhost:9090']
```

### Grafana Dashboard Queries

```promql
# Free page ratio
bolt_freelist_free_pages / (bolt_freelist_free_pages + bolt_freelist_pending_pages)

# Transaction rate
rate(bolt_transactions_total[5m])

# Write latency
histogram_quantile(0.99, sum(rate(bolt_write_duration_seconds_bucket[5m])) by (le))
```

### Alerting Rules

```yaml
groups:
  - name: bolt
    rules:
      - alert: BoltHighOpenTransactions
        expr: bolt_transactions_open > 100
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High number of open Bolt transactions"

      - alert: BoltHighFragmentation
        expr: bolt_freelist_free_pages > 10000
        for: 10m
        labels:
          severity: warning
        annotations:
          summary: "Bolt database may need compaction"
```

---

## Implementation Plan

### Phase 1: Core Metrics (Day 1)
1. Create `metrics` package
2. Implement Prometheus collector
3. Add basic gauges and counters

### Phase 2: Histograms (Day 2)
4. Add timing histograms for operations
5. Implement bucket statistics collector

### Phase 3: Documentation (Day 3)
6. Write usage documentation
7. Create example Grafana dashboard
8. Add alerting rule examples

---

## Backwards Compatibility

This RFC adds a new package and does not modify existing code. Fully backwards compatible.

---

## Alternatives Considered

### Alternative 1: Modify Stats() to Return Prometheus Types

**Rejected**: Would add Prometheus dependency to core package.

### Alternative 2: Push-Based Metrics

**Rejected**: Pull-based (Prometheus style) is more standard and flexible.

### Alternative 3: Only OpenTelemetry

**Rejected**: Prometheus is more widely deployed; support both.

---

## Open Questions

1. **Should we support labels for multiple databases?**
   - Recommendation: Yes, add `database_path` label

2. **Should bucket-level metrics be exposed?**
   - Recommendation: Optional, as it requires iteration

3. **What histogram buckets for timing?**
   - Recommendation: Default Prometheus buckets

---

## Success Criteria

- [ ] Prometheus collector implemented
- [ ] All Stats() fields exposed as metrics
- [ ] Documentation with examples
- [ ] Example Grafana dashboard JSON
- [ ] Unit tests for collector

---

## References

- [Prometheus Go Client](https://github.com/prometheus/client_golang)
- [OpenTelemetry Go](https://opentelemetry.io/docs/instrumentation/go/)
- Current Stats implementation: [`db.go:929`](https://github.com/boltdb/bolt/blob/fd01fc79c553a8e99d512a07e8e0c63d4a3ccfc5/db.go#L929)
