// Package metrics provides Prometheus metrics collection for BoltDB.
package metrics

import (
	"github.com/boltdb/bolt"
	"github.com/prometheus/client_golang/prometheus"
)

// Collector implements prometheus.Collector for Bolt metrics.
// It collects various statistics from a BoltDB database and exposes
// them as Prometheus metrics.
type Collector struct {
	db *bolt.DB

	// Labels
	constLabels prometheus.Labels

	// Freelist gauges
	freePages     *prometheus.Desc
	pendingPages  *prometheus.Desc
	freeAlloc     *prometheus.Desc
	freelistInuse *prometheus.Desc

	// Transaction gauges
	openTx *prometheus.Desc

	// Transaction counters
	totalTx *prometheus.Desc

	// Page counters
	pageCount *prometheus.Desc
	pageAlloc *prometheus.Desc

	// Cursor counters
	cursorCount *prometheus.Desc

	// Node counters
	nodeCount *prometheus.Desc
	nodeDeref *prometheus.Desc

	// Rebalance counters
	rebalance     *prometheus.Desc
	rebalanceTime *prometheus.Desc

	// Split/Spill counters
	split     *prometheus.Desc
	spill     *prometheus.Desc
	spillTime *prometheus.Desc

	// Write counters
	write     *prometheus.Desc
	writeTime *prometheus.Desc
}

// CollectorOpts contains options for creating a Collector.
type CollectorOpts struct {
	// Namespace is the prefix for all metrics. Default is "bolt".
	Namespace string

	// Labels are constant labels to add to all metrics.
	// Useful for distinguishing multiple databases.
	Labels prometheus.Labels
}

// DefaultCollectorOpts returns default options for creating a Collector.
func DefaultCollectorOpts() CollectorOpts {
	return CollectorOpts{
		Namespace: "bolt",
		Labels:    nil,
	}
}

// NewCollector creates a new Collector for the given database.
// The database path is automatically added as a "database" label.
func NewCollector(db *bolt.DB) *Collector {
	return NewCollectorWithOpts(db, DefaultCollectorOpts())
}

// NewCollectorWithOpts creates a new Collector with custom options.
func NewCollectorWithOpts(db *bolt.DB, opts CollectorOpts) *Collector {
	if opts.Namespace == "" {
		opts.Namespace = "bolt"
	}

	// Add database path as a label
	labels := make(prometheus.Labels)
	for k, v := range opts.Labels {
		labels[k] = v
	}
	labels["database"] = db.Path()

	return &Collector{
		db:          db,
		constLabels: labels,

		// Freelist gauges
		freePages: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "freelist", "free_pages"),
			"Number of free pages in the freelist",
			nil, labels,
		),
		pendingPages: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "freelist", "pending_pages"),
			"Number of pending pages in the freelist",
			nil, labels,
		),
		freeAlloc: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "freelist", "free_alloc_bytes"),
			"Total bytes allocated in free pages",
			nil, labels,
		),
		freelistInuse: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "freelist", "inuse_bytes"),
			"Total bytes used by the freelist",
			nil, labels,
		),

		// Transaction gauges
		openTx: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "transactions", "open"),
			"Number of currently open read transactions",
			nil, labels,
		),

		// Transaction counters
		totalTx: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "transactions", "total"),
			"Total number of started read transactions",
			nil, labels,
		),

		// Page counters
		pageCount: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "page", "allocations_total"),
			"Total number of page allocations",
			nil, labels,
		),
		pageAlloc: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "page", "alloc_bytes_total"),
			"Total bytes allocated for pages",
			nil, labels,
		),

		// Cursor counters
		cursorCount: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "cursor", "total"),
			"Total number of cursors created",
			nil, labels,
		),

		// Node counters
		nodeCount: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "node", "allocations_total"),
			"Total number of node allocations",
			nil, labels,
		),
		nodeDeref: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "node", "dereferences_total"),
			"Total number of node dereferences",
			nil, labels,
		),

		// Rebalance counters
		rebalance: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "rebalance", "total"),
			"Total number of node rebalances",
			nil, labels,
		),
		rebalanceTime: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "rebalance", "seconds_total"),
			"Total time spent rebalancing in seconds",
			nil, labels,
		),

		// Split/Spill counters
		split: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "split", "total"),
			"Total number of nodes split",
			nil, labels,
		),
		spill: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "spill", "total"),
			"Total number of nodes spilled",
			nil, labels,
		),
		spillTime: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "spill", "seconds_total"),
			"Total time spent spilling in seconds",
			nil, labels,
		),

		// Write counters
		write: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "write", "total"),
			"Total number of writes performed",
			nil, labels,
		),
		writeTime: prometheus.NewDesc(
			prometheus.BuildFQName(opts.Namespace, "write", "seconds_total"),
			"Total time spent writing to disk in seconds",
			nil, labels,
		),
	}
}

// Describe sends the super-set of all possible descriptors of metrics
// collected by this Collector to the provided channel.
func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	// Freelist gauges
	ch <- c.freePages
	ch <- c.pendingPages
	ch <- c.freeAlloc
	ch <- c.freelistInuse

	// Transaction metrics
	ch <- c.openTx
	ch <- c.totalTx

	// Page metrics
	ch <- c.pageCount
	ch <- c.pageAlloc

	// Cursor metrics
	ch <- c.cursorCount

	// Node metrics
	ch <- c.nodeCount
	ch <- c.nodeDeref

	// Rebalance metrics
	ch <- c.rebalance
	ch <- c.rebalanceTime

	// Split/Spill metrics
	ch <- c.split
	ch <- c.spill
	ch <- c.spillTime

	// Write metrics
	ch <- c.write
	ch <- c.writeTime
}

// Collect fetches the statistics from the database and delivers them
// as Prometheus metrics.
func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	stats := c.db.Stats()

	// Freelist gauges
	ch <- prometheus.MustNewConstMetric(c.freePages, prometheus.GaugeValue, float64(stats.FreePageN))
	ch <- prometheus.MustNewConstMetric(c.pendingPages, prometheus.GaugeValue, float64(stats.PendingPageN))
	ch <- prometheus.MustNewConstMetric(c.freeAlloc, prometheus.GaugeValue, float64(stats.FreeAlloc))
	ch <- prometheus.MustNewConstMetric(c.freelistInuse, prometheus.GaugeValue, float64(stats.FreelistInuse))

	// Transaction gauges
	ch <- prometheus.MustNewConstMetric(c.openTx, prometheus.GaugeValue, float64(stats.OpenTxN))

	// Transaction counters
	ch <- prometheus.MustNewConstMetric(c.totalTx, prometheus.CounterValue, float64(stats.TxN))

	// Page counters
	ch <- prometheus.MustNewConstMetric(c.pageCount, prometheus.CounterValue, float64(stats.TxStats.PageCount))
	ch <- prometheus.MustNewConstMetric(c.pageAlloc, prometheus.CounterValue, float64(stats.TxStats.PageAlloc))

	// Cursor counters
	ch <- prometheus.MustNewConstMetric(c.cursorCount, prometheus.CounterValue, float64(stats.TxStats.CursorCount))

	// Node counters
	ch <- prometheus.MustNewConstMetric(c.nodeCount, prometheus.CounterValue, float64(stats.TxStats.NodeCount))
	ch <- prometheus.MustNewConstMetric(c.nodeDeref, prometheus.CounterValue, float64(stats.TxStats.NodeDeref))

	// Rebalance counters
	ch <- prometheus.MustNewConstMetric(c.rebalance, prometheus.CounterValue, float64(stats.TxStats.Rebalance))
	ch <- prometheus.MustNewConstMetric(c.rebalanceTime, prometheus.CounterValue, stats.TxStats.RebalanceTime.Seconds())

	// Split/Spill counters
	ch <- prometheus.MustNewConstMetric(c.split, prometheus.CounterValue, float64(stats.TxStats.Split))
	ch <- prometheus.MustNewConstMetric(c.spill, prometheus.CounterValue, float64(stats.TxStats.Spill))
	ch <- prometheus.MustNewConstMetric(c.spillTime, prometheus.CounterValue, stats.TxStats.SpillTime.Seconds())

	// Write counters
	ch <- prometheus.MustNewConstMetric(c.write, prometheus.CounterValue, float64(stats.TxStats.Write))
	ch <- prometheus.MustNewConstMetric(c.writeTime, prometheus.CounterValue, stats.TxStats.WriteTime.Seconds())
}
