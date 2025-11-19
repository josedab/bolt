# Bolt Metrics

This package provides Prometheus metrics collection for BoltDB databases.

## Installation

```go
import "github.com/boltdb/bolt/metrics"
```

## Quick Start

```go
package main

import (
    "net/http"
    "log"

    "github.com/boltdb/bolt"
    "github.com/boltdb/bolt/metrics"
    "github.com/prometheus/client_golang/prometheus"
    "github.com/prometheus/client_golang/prometheus/promhttp"
)

func main() {
    // Open database
    db, err := bolt.Open("my.db", 0600, nil)
    if err != nil {
        log.Fatal(err)
    }
    defer db.Close()

    // Create and register collector
    collector := metrics.NewCollector(db)
    prometheus.MustRegister(collector)

    // Expose metrics endpoint
    http.Handle("/metrics", promhttp.Handler())
    log.Fatal(http.ListenAndServe(":9090", nil))
}
```

## Configuration Options

### Custom Namespace

Change the metric prefix from the default `bolt_` to a custom namespace:

```go
opts := metrics.CollectorOpts{
    Namespace: "myapp",
}
collector := metrics.NewCollectorWithOpts(db, opts)
```

This will produce metrics like `myapp_freelist_free_pages` instead of `bolt_freelist_free_pages`.

### Custom Labels

Add custom labels to all metrics:

```go
opts := metrics.CollectorOpts{
    Labels: prometheus.Labels{
        "environment": "production",
        "region":      "us-east-1",
    },
}
collector := metrics.NewCollectorWithOpts(db, opts)
```

### Multiple Databases

Each collector automatically adds a `database` label with the database path:

```go
db1, _ := bolt.Open("users.db", 0600, nil)
db2, _ := bolt.Open("orders.db", 0600, nil)

prometheus.MustRegister(metrics.NewCollector(db1))
prometheus.MustRegister(metrics.NewCollector(db2))
```

## Available Metrics

### Freelist Metrics (Gauges)

| Metric | Description |
|--------|-------------|
| `bolt_freelist_free_pages` | Number of free pages in the freelist |
| `bolt_freelist_pending_pages` | Number of pending pages in the freelist |
| `bolt_freelist_free_alloc_bytes` | Total bytes allocated in free pages |
| `bolt_freelist_inuse_bytes` | Total bytes used by the freelist |

### Transaction Metrics

| Metric | Type | Description |
|--------|------|-------------|
| `bolt_transactions_open` | Gauge | Number of currently open read transactions |
| `bolt_transactions_total` | Counter | Total number of started read transactions |

### Page Metrics (Counters)

| Metric | Description |
|--------|-------------|
| `bolt_page_allocations_total` | Total number of page allocations |
| `bolt_page_alloc_bytes_total` | Total bytes allocated for pages |

### Cursor Metrics (Counters)

| Metric | Description |
|--------|-------------|
| `bolt_cursor_total` | Total number of cursors created |

### Node Metrics (Counters)

| Metric | Description |
|--------|-------------|
| `bolt_node_allocations_total` | Total number of node allocations |
| `bolt_node_dereferences_total` | Total number of node dereferences |

### Operation Metrics (Counters)

| Metric | Description |
|--------|-------------|
| `bolt_rebalance_total` | Total number of node rebalances |
| `bolt_rebalance_seconds_total` | Total time spent rebalancing in seconds |
| `bolt_split_total` | Total number of nodes split |
| `bolt_spill_total` | Total number of nodes spilled |
| `bolt_spill_seconds_total` | Total time spent spilling in seconds |
| `bolt_write_total` | Total number of writes performed |
| `bolt_write_seconds_total` | Total time spent writing to disk in seconds |

## Prometheus Configuration

Add to your `prometheus.yml`:

```yaml
scrape_configs:
  - job_name: 'bolt'
    static_configs:
      - targets: ['localhost:9090']
    scrape_interval: 15s
```

## Example Queries

### Transaction Rate

```promql
rate(bolt_transactions_total[5m])
```

### Write Operations per Second

```promql
rate(bolt_write_total[5m])
```

### Average Write Latency

```promql
rate(bolt_write_seconds_total[5m]) / rate(bolt_write_total[5m])
```

### Free Page Ratio

```promql
bolt_freelist_free_pages / (bolt_freelist_free_pages + bolt_freelist_pending_pages)
```

### Memory Usage Trend

```promql
bolt_page_alloc_bytes_total
```

## Alerting Rules

See [examples/alerts.yml](examples/alerts.yml) for example alerting rules.

## Grafana Dashboard

See [examples/dashboard.json](examples/dashboard.json) for an example Grafana dashboard.

## Limitations

### Per-Operation Histograms

The current implementation exposes total time counters (e.g., `bolt_write_seconds_total`) rather than histograms or summaries for individual operation durations. This is because BoltDB's Stats only tracks cumulative totals, not per-operation timing.

To calculate average latencies, use Prometheus rate functions:

```promql
# Average write latency
rate(bolt_write_seconds_total[5m]) / rate(bolt_write_total[5m])

# Average rebalance latency
rate(bolt_rebalance_seconds_total[5m]) / rate(bolt_rebalance_total[5m])
```

### Bucket-Level Metrics

Bucket-level metrics are not exposed by default as they require iterating over all buckets, which can be expensive for large databases.

## License

Same as BoltDB - MIT License.
