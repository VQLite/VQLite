package conc

import "github.com/prometheus/client_golang/prometheus"

var (
	cgoPoolCapacityDesc = prometheus.NewDesc(
		"vqlite_cgo_pool_capacity",
		"Configured worker capacity of a VQLite cgo pool.",
		[]string{"pool"},
		nil,
	)
	cgoPoolRunningDesc = prometheus.NewDesc(
		"vqlite_cgo_pool_running",
		"Number of workers currently running in a VQLite cgo pool.",
		[]string{"pool"},
		nil,
	)
	cgoPoolFreeDesc = prometheus.NewDesc(
		"vqlite_cgo_pool_free",
		"Number of idle workers in a VQLite cgo pool.",
		[]string{"pool"},
		nil,
	)
	cgoPoolWaitingDesc = prometheus.NewDesc(
		"vqlite_cgo_pool_waiting",
		"Number of tasks waiting for a worker in a VQLite cgo pool.",
		[]string{"pool"},
		nil,
	)
	cgoPoolClosedDesc = prometheus.NewDesc(
		"vqlite_cgo_pool_closed",
		"Whether a VQLite cgo pool is closed. 1 means closed, 0 means open or not initialized.",
		[]string{"pool"},
		nil,
	)
)

func init() {
	prometheus.MustRegister(cgoPoolCollector{})
}

type cgoPoolCollector struct{}

func (cgoPoolCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- cgoPoolCapacityDesc
	ch <- cgoPoolRunningDesc
	ch <- cgoPoolFreeDesc
	ch <- cgoPoolWaitingDesc
	ch <- cgoPoolClosedDesc
}

func (cgoPoolCollector) Collect(ch chan<- prometheus.Metric) {
	for _, stat := range SnapshotCGOPoolStats() {
		closed := 0.0
		if stat.Closed {
			closed = 1.0
		}
		ch <- prometheus.MustNewConstMetric(cgoPoolCapacityDesc, prometheus.GaugeValue, float64(stat.Cap), stat.Name)
		ch <- prometheus.MustNewConstMetric(cgoPoolRunningDesc, prometheus.GaugeValue, float64(stat.Running), stat.Name)
		ch <- prometheus.MustNewConstMetric(cgoPoolFreeDesc, prometheus.GaugeValue, float64(stat.Free), stat.Name)
		ch <- prometheus.MustNewConstMetric(cgoPoolWaitingDesc, prometheus.GaugeValue, float64(stat.Waiting), stat.Name)
		ch <- prometheus.MustNewConstMetric(cgoPoolClosedDesc, prometheus.GaugeValue, closed, stat.Name)
	}
}
