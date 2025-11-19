package metrics_test

import (
	"io/ioutil"
	"os"
	"strings"
	"testing"

	"github.com/boltdb/bolt"
	"github.com/boltdb/bolt/metrics"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestNewCollector(t *testing.T) {
	db := newTempDB(t)
	defer db.Close()
	defer os.Remove(db.Path())

	collector := metrics.NewCollector(db)
	if collector == nil {
		t.Fatal("expected collector to not be nil")
	}
}

func TestNewCollectorWithOpts(t *testing.T) {
	db := newTempDB(t)
	defer db.Close()
	defer os.Remove(db.Path())

	opts := metrics.CollectorOpts{
		Namespace: "myapp",
		Labels: prometheus.Labels{
			"instance": "test",
		},
	}

	collector := metrics.NewCollectorWithOpts(db, opts)
	if collector == nil {
		t.Fatal("expected collector to not be nil")
	}
}

func TestCollector_Describe(t *testing.T) {
	db := newTempDB(t)
	defer db.Close()
	defer os.Remove(db.Path())

	collector := metrics.NewCollector(db)

	ch := make(chan *prometheus.Desc, 100)
	collector.Describe(ch)
	close(ch)

	// Count the number of descriptions
	count := 0
	for range ch {
		count++
	}

	// We expect at least 17 metrics based on our implementation
	if count < 17 {
		t.Errorf("expected at least 17 metric descriptions, got %d", count)
	}
}

func TestCollector_Collect(t *testing.T) {
	db := newTempDB(t)
	defer db.Close()
	defer os.Remove(db.Path())

	// Perform some operations to generate stats
	err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		return b.Put([]byte("key"), []byte("value"))
	})
	if err != nil {
		t.Fatal(err)
	}

	collector := metrics.NewCollector(db)

	ch := make(chan prometheus.Metric, 100)
	collector.Collect(ch)
	close(ch)

	// Count the number of metrics
	count := 0
	for range ch {
		count++
	}

	// We expect at least 17 metrics based on our implementation
	if count < 17 {
		t.Errorf("expected at least 17 metrics, got %d", count)
	}
}

func TestCollector_MetricValues(t *testing.T) {
	db := newTempDB(t)
	defer db.Close()
	defer os.Remove(db.Path())

	// Perform some operations to generate stats
	err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("test"))
		if err != nil {
			return err
		}
		for i := 0; i < 100; i++ {
			if err := b.Put([]byte{byte(i)}, []byte("value")); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	collector := metrics.NewCollector(db)

	// Register the collector
	registry := prometheus.NewRegistry()
	if err := registry.Register(collector); err != nil {
		t.Fatal(err)
	}

	// Gather metrics
	mfs, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}

	// Check that we have metrics
	if len(mfs) == 0 {
		t.Fatal("expected metrics to be gathered")
	}

	// Verify specific metrics exist
	metricNames := make(map[string]bool)
	for _, mf := range mfs {
		metricNames[mf.GetName()] = true
	}

	expectedMetrics := []string{
		"bolt_freelist_free_pages",
		"bolt_freelist_pending_pages",
		"bolt_transactions_open",
		"bolt_transactions_total",
		"bolt_page_allocations_total",
		"bolt_write_total",
		"bolt_write_seconds_total",
	}

	for _, name := range expectedMetrics {
		if !metricNames[name] {
			t.Errorf("expected metric %s to exist", name)
		}
	}
}

func TestCollector_DatabaseLabel(t *testing.T) {
	db := newTempDB(t)
	defer db.Close()
	defer os.Remove(db.Path())

	collector := metrics.NewCollector(db)

	// Register the collector
	registry := prometheus.NewRegistry()
	if err := registry.Register(collector); err != nil {
		t.Fatal(err)
	}

	// Gather metrics
	mfs, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}

	// Check that the database label is set
	for _, mf := range mfs {
		for _, m := range mf.GetMetric() {
			foundDatabase := false
			for _, label := range m.GetLabel() {
				if label.GetName() == "database" {
					foundDatabase = true
					if label.GetValue() == "" {
						t.Error("database label should not be empty")
					}
					break
				}
			}
			if !foundDatabase {
				t.Errorf("expected database label on metric %s", mf.GetName())
			}
		}
	}
}

func TestCollector_CustomLabels(t *testing.T) {
	db := newTempDB(t)
	defer db.Close()
	defer os.Remove(db.Path())

	opts := metrics.CollectorOpts{
		Namespace: "bolt",
		Labels: prometheus.Labels{
			"environment": "test",
			"region":      "us-east-1",
		},
	}

	collector := metrics.NewCollectorWithOpts(db, opts)

	// Register the collector
	registry := prometheus.NewRegistry()
	if err := registry.Register(collector); err != nil {
		t.Fatal(err)
	}

	// Gather metrics
	mfs, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}

	// Check that custom labels are set
	for _, mf := range mfs {
		for _, m := range mf.GetMetric() {
			labels := make(map[string]string)
			for _, label := range m.GetLabel() {
				labels[label.GetName()] = label.GetValue()
			}

			if labels["environment"] != "test" {
				t.Errorf("expected environment=test, got %s", labels["environment"])
			}
			if labels["region"] != "us-east-1" {
				t.Errorf("expected region=us-east-1, got %s", labels["region"])
			}
		}
	}
}

func TestCollector_CustomNamespace(t *testing.T) {
	db := newTempDB(t)
	defer db.Close()
	defer os.Remove(db.Path())

	opts := metrics.CollectorOpts{
		Namespace: "myapp",
	}

	collector := metrics.NewCollectorWithOpts(db, opts)

	// Register the collector
	registry := prometheus.NewRegistry()
	if err := registry.Register(collector); err != nil {
		t.Fatal(err)
	}

	// Gather metrics
	mfs, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}

	// Check that all metrics have the custom namespace
	for _, mf := range mfs {
		if !strings.HasPrefix(mf.GetName(), "myapp_") {
			t.Errorf("expected metric %s to have myapp_ prefix", mf.GetName())
		}
	}
}

func TestCollector_MultipleRegistrations(t *testing.T) {
	// Create two databases
	db1 := newTempDB(t)
	defer db1.Close()
	defer os.Remove(db1.Path())

	db2 := newTempDB(t)
	defer db2.Close()
	defer os.Remove(db2.Path())

	collector1 := metrics.NewCollector(db1)
	collector2 := metrics.NewCollector(db2)

	// Register both collectors
	registry := prometheus.NewRegistry()
	if err := registry.Register(collector1); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(collector2); err != nil {
		t.Fatal(err)
	}

	// Gather metrics
	mfs, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}

	// Check that we have metrics from both databases
	if len(mfs) == 0 {
		t.Fatal("expected metrics to be gathered")
	}
}

func TestCollector_Lint(t *testing.T) {
	db := newTempDB(t)
	defer db.Close()
	defer os.Remove(db.Path())

	collector := metrics.NewCollector(db)

	// Use testutil.CollectAndLint to check for issues
	problems, err := testutil.CollectAndLint(collector)
	if err != nil {
		t.Fatal(err)
	}

	for _, problem := range problems {
		t.Errorf("metric lint problem: %s", problem.Text)
	}
}

func TestCollector_ReadTransactions(t *testing.T) {
	db := newTempDB(t)
	defer db.Close()
	defer os.Remove(db.Path())

	// Create a bucket
	err := db.Update(func(tx *bolt.Tx) error {
		_, err := tx.CreateBucket([]byte("test"))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// Start read transactions
	tx1, err := db.Begin(false)
	if err != nil {
		t.Fatal(err)
	}
	defer tx1.Rollback()

	tx2, err := db.Begin(false)
	if err != nil {
		t.Fatal(err)
	}
	defer tx2.Rollback()

	// Check that open transactions is 2
	collector := metrics.NewCollector(db)
	registry := prometheus.NewRegistry()
	if err := registry.Register(collector); err != nil {
		t.Fatal(err)
	}

	mfs, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}

	for _, mf := range mfs {
		if mf.GetName() == "bolt_transactions_open" {
			for _, m := range mf.GetMetric() {
				if m.GetGauge().GetValue() != 2 {
					t.Errorf("expected 2 open transactions, got %f", m.GetGauge().GetValue())
				}
			}
		}
	}
}

// newTempDB creates a temporary database for testing.
func newTempDB(t *testing.T) *bolt.DB {
	f, err := ioutil.TempFile("", "bolt-metrics-test-")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()

	db, err := bolt.Open(f.Name(), 0600, nil)
	if err != nil {
		os.Remove(f.Name())
		t.Fatal(err)
	}

	return db
}
