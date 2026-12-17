/*
 *     Copyright 2026 The Dragonfly Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package nydus

import (
	"bytes"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	humanize "github.com/dustin/go-humanize"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

const (
	// SnapshotOpPrepare is the containerd Prepare snapshotter operation label value.
	SnapshotOpPrepare = "prepare"

	// SnapshotOpCommit is the containerd Commit snapshotter operation label value.
	SnapshotOpCommit = "commit"

	// SnapshotOpMounts is the containerd Mounts snapshotter operation label value.
	SnapshotOpMounts = "mounts"

	// metricBootstrapPullTotal is the counter of bootstrap pull attempts.
	metricBootstrapPullTotal = "nydus_snapshotter_bootstrap_pull_total"

	// metricBootstrapPullFailure is the counter of failed bootstrap pulls.
	metricBootstrapPullFailure = "nydus_snapshotter_bootstrap_pull_failure_total"

	// metricBootstrapPullDuration is the histogram of bootstrap pull latencies in milliseconds.
	metricBootstrapPullDuration = "nydus_snapshotter_bootstrap_pull_duration_milliseconds"

	// metricDaemonStartTotal is the counter of nydusd start attempts.
	metricDaemonStartTotal = "nydus_snapshotter_daemon_start_total"

	// metricDaemonStartFailure is the counter of failed nydusd starts.
	metricDaemonStartFailure = "nydus_snapshotter_daemon_start_failure_total"

	// metricDaemonStartDuration is the histogram of nydusd start latencies in milliseconds.
	metricDaemonStartDuration = "nydus_snapshotter_daemon_start_duration_milliseconds"

	// metricDaemonUnexpectedExit is the counter of unexpected nydusd exits.
	metricDaemonUnexpectedExit = "nydus_snapshotter_daemon_unexpected_exit_total"

	// metricRunningDaemons is the gauge of active nydusd processes.
	metricRunningDaemons = "nydus_snapshotter_running_daemons"

	// metricUnresponsiveDaemons is the gauge of unresponsive nydusd processes.
	metricUnresponsiveDaemons = "nydus_snapshotter_unresponsive_daemons"

	// metricSnapshotOpTotal is the counter of snapshotter operations.
	metricSnapshotOpTotal = "nydus_snapshotter_snapshot_operation_total"

	// metricSnapshotOpFailure is the counter of failed snapshotter operations.
	metricSnapshotOpFailure = "nydus_snapshotter_snapshot_operation_failure_total"

	// metricSnapshotOpDuration is the histogram of snapshotter operation latencies in milliseconds.
	metricSnapshotOpDuration = "nydus_snapshotter_snapshot_operation_duration_milliseconds"

	// metricBackendFetchTokenTotal is the counter of nydusd registry bearer token exchanges.
	metricBackendFetchTokenTotal = "nydus_backend_fetch_token_total"

	// metricBackendFetchTokenFailure is the counter of failed bearer token exchanges.
	metricBackendFetchTokenFailure = "nydus_backend_fetch_token_failure_total"

	// metricBackendFetchTokenDuration is the histogram of bearer token exchange latencies in milliseconds.
	metricBackendFetchTokenDuration = "nydus_backend_fetch_token_duration_milliseconds"

	// metricBackendReadTotal is the counter of backend read operations.
	metricBackendReadTotal = "nydus_backend_read_total"

	// metricBackendReadFailure is the counter of failed backend read operations.
	metricBackendReadFailure = "nydus_backend_read_failure_total"

	// metricBackendReadBytes is the counter of bytes read from backends.
	metricBackendReadBytes = "nydus_backend_read_bytes_total"

	// metricBackendReadDuration is the histogram of backend read latencies in milliseconds.
	metricBackendReadDuration = "nydus_backend_read_duration_milliseconds"

	// metricPrefetchTaskTotal is the counter of background prefetch tasks.
	metricPrefetchTaskTotal = "nydus_storage_prefetch_task_total"

	// metricPrefetchTaskFailure is the counter of failed background prefetch tasks.
	metricPrefetchTaskFailure = "nydus_storage_prefetch_task_failure_total"

	// metricCacheReadTotal is the counter of local blob cache read hits.
	metricCacheReadTotal = "nydus_cache_read_total"

	// metricCacheReadBytes is the counter of bytes served from local blob cache.
	metricCacheReadBytes = "nydus_cache_read_bytes_total"

	// metricCacheWriteTotal is the counter of local blob cache writes.
	metricCacheWriteTotal = "nydus_cache_write_total"

	// metricCacheWriteFailure is the counter of failed local blob cache writes.
	metricCacheWriteFailure = "nydus_cache_write_failure_total"

	// metricCacheWriteBytes is the counter of bytes written to local blob cache.
	metricCacheWriteBytes = "nydus_cache_write_bytes_total"

	// metricCacheBytes is the gauge of cached and uncached blob bytes.
	metricCacheBytes = "nydus_cache_bytes"

	// metricFSOpTotal is the counter of FUSE filesystem operations.
	metricFSOpTotal = "nydus_fs_op_total"

	// metricFSOpFailure is the counter of failed FUSE filesystem operations.
	metricFSOpFailure = "nydus_fs_op_failure_total"

	// metricFSOpDuration is the histogram of FUSE operation latencies in milliseconds.
	metricFSOpDuration = "nydus_fs_op_duration_milliseconds"

	// labelOperation is the Prometheus operation label name.
	labelOperation = "operation"

	// labelType is the Prometheus backend read type label name.
	labelType = "type"

	// labelSource is the Prometheus backend read source label name.
	labelSource = "source"

	// labelStatus is the Prometheus cache bytes status label name.
	labelStatus = "status"

	// backendReadTypeOndemand is the on-demand backend read type label value.
	backendReadTypeOndemand = "ondemand"

	// backendReadTypePrefetch is the background prefetch read type label value.
	backendReadTypePrefetch = "prefetch"

	// fsOpRead is the FUSE read operation label value.
	fsOpRead = "read"

	// cacheStatusCached is the cached byte gauge status label value.
	cacheStatusCached = "cached"

	// cacheStatusUncached is the uncached byte gauge status label value.
	cacheStatusUncached = "uncached"
)

// CounterPair holds the total and failure counters of an operation.
type CounterPair struct {
	// Total is the total number of operations attempted.
	Total uint64

	// Failure is the number of failed operations.
	Failure uint64
}

// Add returns the sum of c and o.
func (c *CounterPair) Add(o *CounterPair) CounterPair {
	return CounterPair{
		Total:   c.Total + o.Total,
		Failure: c.Failure + o.Failure,
	}
}

// Sub returns c minus o clamped at zero.
func (c *CounterPair) Sub(o *CounterPair) CounterPair {
	return CounterPair{
		Total:   subClamped(c.Total, o.Total),
		Failure: subClamped(c.Failure, o.Failure),
	}
}

// Succeeded returns the number of successful operations.
func (c *CounterPair) Succeeded() uint64 {
	return subClamped(c.Total, c.Failure)
}

// Bucket is one cumulative Prometheus histogram bucket.
type Bucket struct {
	// UpperBound is the inclusive upper bound of the bucket in milliseconds.
	UpperBound float64

	// Count is the cumulative observation count up to UpperBound.
	Count uint64
}

// Histogram represents a Prometheus cumulative histogram in milliseconds.
type Histogram struct {
	// Count is the total number of observations.
	Count uint64

	// Sum is the sum of all observed durations in milliseconds.
	Sum float64

	// Buckets holds the sorted cumulative buckets.
	Buckets []Bucket
}

// Add merges another histogram with compatible bucket boundaries into a new Histogram.
func (h *Histogram) Add(o *Histogram) Histogram {
	if o.Count == 0 && len(o.Buckets) == 0 {
		return h.clone()
	}
	if h.Count == 0 && len(h.Buckets) == 0 {
		return o.clone()
	}

	byBound := make(map[float64]uint64, len(h.Buckets)+len(o.Buckets))
	for _, b := range h.Buckets {
		byBound[b.UpperBound] += b.Count
	}
	for _, b := range o.Buckets {
		byBound[b.UpperBound] += b.Count
	}

	bounds := make([]float64, 0, len(byBound))
	for ub := range byBound {
		bounds = append(bounds, ub)
	}
	slices.Sort(bounds)

	buckets := make([]Bucket, 0, len(bounds))
	for _, ub := range bounds {
		buckets = append(buckets, Bucket{UpperBound: ub, Count: byBound[ub]})
	}

	return Histogram{
		Count:   h.Count + o.Count,
		Sum:     h.Sum + o.Sum,
		Buckets: buckets,
	}
}

// Sub returns the delta histogram h minus o, clamped at zero in case of process restarts.
func (h *Histogram) Sub(o *Histogram) Histogram {
	if h.Count < o.Count {
		return h.clone()
	}

	beforeByBound := make(map[float64]uint64, len(o.Buckets))
	for _, b := range o.Buckets {
		beforeByBound[b.UpperBound] = b.Count
	}

	buckets := make([]Bucket, 0, len(h.Buckets))
	for _, b := range h.Buckets {
		buckets = append(buckets, Bucket{
			UpperBound: b.UpperBound,
			Count:      subClamped(b.Count, beforeByBound[b.UpperBound]),
		})
	}

	sum := h.Sum - o.Sum
	if sum < 0 {
		sum = 0
	}

	return Histogram{
		Count:   h.Count - o.Count,
		Sum:     sum,
		Buckets: buckets,
	}
}

// Average returns the arithmetic mean in milliseconds, zero if empty.
func (h *Histogram) Average() float64 {
	if h.Count == 0 {
		return 0
	}

	return h.Sum / float64(h.Count)
}

// Quantile estimates the q-th quantile (0 <= q <= 1) using Prometheus linear bucket interpolation.
func (h *Histogram) Quantile(q float64) float64 {
	if h.Count == 0 || len(h.Buckets) == 0 || q <= 0 {
		return 0
	}

	// Ensure +Inf sentinel exists and counts are monotonic.
	buckets := make([]Bucket, 0, len(h.Buckets)+1)
	var prev uint64
	hasInf := false
	for _, b := range h.Buckets {
		c := max(b.Count, prev)
		if math.IsInf(b.UpperBound, 1) {
			hasInf = true
			c = max(c, h.Count)
		}
		buckets = append(buckets, Bucket{UpperBound: b.UpperBound, Count: c})
		prev = c
	}
	if !hasInf {
		buckets = append(buckets, Bucket{UpperBound: math.Inf(1), Count: max(h.Count, prev)})
	}

	total := float64(buckets[len(buckets)-1].Count)
	if total == 0 {
		return 0
	}
	if q >= 1 {
		if len(buckets) >= 2 {
			return buckets[len(buckets)-2].UpperBound
		}

		return 0
	}

	rank := q * total
	for i, b := range buckets {
		if float64(b.Count) < rank {
			continue
		}

		if math.IsInf(b.UpperBound, 1) {
			if i == 0 {
				return 0
			}

			return buckets[i-1].UpperBound
		}

		var lowerBound float64
		var lowerCount float64
		if i > 0 {
			lowerBound = buckets[i-1].UpperBound
			lowerCount = float64(buckets[i-1].Count)
		}

		bucketCount := float64(b.Count) - lowerCount
		if bucketCount <= 0 {
			return b.UpperBound
		}

		return lowerBound + (b.UpperBound-lowerBound)*(rank-lowerCount)/bucketCount
	}

	return buckets[len(buckets)-1].UpperBound
}

// clone returns a deep copy of h.
func (h *Histogram) clone() Histogram {
	cp := Histogram{Count: h.Count, Sum: h.Sum}
	if len(h.Buckets) > 0 {
		cp.Buckets = make([]Bucket, len(h.Buckets))
		copy(cp.Buckets, h.Buckets)
	}

	return cp
}

// OpMetrics bundles counters and latency histogram for one operation.
type OpMetrics struct {
	// Counts records total and failed operations.
	Counts CounterPair

	// Duration records the latency histogram in milliseconds.
	Duration Histogram
}

// Add returns the sum of m and o.
func (m *OpMetrics) Add(o *OpMetrics) OpMetrics {
	return OpMetrics{
		Counts:   m.Counts.Add(&o.Counts),
		Duration: m.Duration.Add(&o.Duration),
	}
}

// Sub returns m minus o.
func (m *OpMetrics) Sub(o *OpMetrics) OpMetrics {
	return OpMetrics{
		Counts:   m.Counts.Sub(&o.Counts),
		Duration: m.Duration.Sub(&o.Duration),
	}
}

// BackendReadMetrics holds counters, latency and per-source bytes for backend reads.
type BackendReadMetrics struct {
	// Op records read counts and latency histogram.
	Op OpMetrics

	// Bytes is the total bytes read across all backend sources.
	Bytes uint64

	// BySource breaks down bytes read by source label (e.g. http, p2p).
	BySource map[string]uint64
}

// Add returns the sum of b and o.
func (b *BackendReadMetrics) Add(o *BackendReadMetrics) BackendReadMetrics {
	bySource := make(map[string]uint64, len(b.BySource)+len(o.BySource))
	maps.Copy(bySource, b.BySource)
	for k, v := range o.BySource {
		bySource[k] += v
	}

	return BackendReadMetrics{
		Op:       b.Op.Add(&o.Op),
		Bytes:    b.Bytes + o.Bytes,
		BySource: bySource,
	}
}

// Sub returns b minus o clamped at zero.
func (b *BackendReadMetrics) Sub(o *BackendReadMetrics) BackendReadMetrics {
	bySource := make(map[string]uint64, len(b.BySource))
	for k, v := range b.BySource {
		if delta := subClamped(v, o.BySource[k]); delta > 0 {
			bySource[k] = delta
		}
	}

	return BackendReadMetrics{
		Op:       b.Op.Sub(&o.Op),
		Bytes:    subClamped(b.Bytes, o.Bytes),
		BySource: bySource,
	}
}

// FormatSources formats the per-source byte breakdown for report output.
func (b *BackendReadMetrics) FormatSources() string {
	if len(b.BySource) == 0 {
		return "none"
	}

	keys := make([]string, 0, len(b.BySource))
	for k := range b.BySource {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %s", k, humanize.IBytes(b.BySource[k])))
	}

	return strings.Join(parts, ", ")
}

// Metrics holds a snapshot or delta of nydus-snapshotter and nydus daemon metrics.
type Metrics struct {
	// BootstrapPull records snapshotter bootstrap download and unpack operations.
	BootstrapPull OpMetrics

	// DaemonStart records nydusd startup operations.
	DaemonStart OpMetrics

	// DaemonUnexpectedExit is the counter of unexpected nydusd exits.
	DaemonUnexpectedExit uint64

	// RunningDaemons is the live gauge of active nydusd processes.
	RunningDaemons uint64

	// UnresponsiveDaemons is the live gauge of unresponsive nydusd processes.
	UnresponsiveDaemons uint64

	// SnapshotOps maps snapshotter operation names (prepare, commit, mounts) to metrics.
	SnapshotOps map[string]OpMetrics

	// BackendFetchToken records nydusd registry bearer token exchanges.
	BackendFetchToken OpMetrics

	// BackendOndemand records on-demand backend read operations and bytes.
	BackendOndemand BackendReadMetrics

	// BackendPrefetch records background prefetch read operations and bytes.
	BackendPrefetch BackendReadMetrics

	// PrefetchTasks records background prefetch task completion counts.
	PrefetchTasks CounterPair

	// FSOpRead records FUSE read operation counts and latency.
	FSOpRead OpMetrics

	// FSOpAll records all FUSE operation counts and latency.
	FSOpAll OpMetrics

	// CacheReadTotal is the counter of local blob cache read hits.
	CacheReadTotal uint64

	// CacheReadBytes is the counter of bytes served from local blob cache.
	CacheReadBytes uint64

	// CacheWriteTotal is the counter of local blob cache writes.
	CacheWriteTotal uint64

	// CacheWriteFailure is the counter of failed local blob cache writes.
	CacheWriteFailure uint64

	// CacheWriteBytes is the counter of bytes written to local blob cache.
	CacheWriteBytes uint64

	// CacheCachedBytes is the live gauge of uncompressed bytes present in local blob cache.
	CacheCachedBytes uint64

	// CacheUncachedBytes is the live gauge of uncompressed bytes not yet in local blob cache.
	CacheUncachedBytes uint64
}

// Parse parses Prometheus text exposition from nydus-snapshotter /metrics into m.
func (m *Metrics) Parse(raw []byte) error {
	parser := expfmt.NewTextParser(model.UTF8Validation)
	rawFamilies, err := parser.TextToMetricFamilies(bytes.NewReader(raw))
	if err != nil {
		return err
	}

	families := metricFamilies(rawFamilies)
	*m = Metrics{
		SnapshotOps:     make(map[string]OpMetrics),
		BackendOndemand: BackendReadMetrics{BySource: make(map[string]uint64)},
		BackendPrefetch: BackendReadMetrics{BySource: make(map[string]uint64)},
	}

	m.BootstrapPull.Counts.Total = families.sumCounter(metricBootstrapPullTotal)
	m.BootstrapPull.Counts.Failure = families.sumCounter(metricBootstrapPullFailure)
	m.BootstrapPull.Duration = families.sumHistogram(metricBootstrapPullDuration)

	m.DaemonStart.Counts.Total = families.sumCounter(metricDaemonStartTotal)
	m.DaemonStart.Counts.Failure = families.sumCounter(metricDaemonStartFailure)
	m.DaemonStart.Duration = families.sumHistogram(metricDaemonStartDuration)
	m.DaemonUnexpectedExit = families.sumCounter(metricDaemonUnexpectedExit)
	m.RunningDaemons = families.sumGauge(metricRunningDaemons)
	m.UnresponsiveDaemons = families.sumGauge(metricUnresponsiveDaemons)

	families.parseSnapshotOps(m.SnapshotOps)

	m.BackendFetchToken.Counts.Total = families.sumCounter(metricBackendFetchTokenTotal)
	m.BackendFetchToken.Counts.Failure = families.sumCounter(metricBackendFetchTokenFailure)
	m.BackendFetchToken.Duration = families.sumHistogram(metricBackendFetchTokenDuration)

	families.parseBackendReads(&m.BackendOndemand, &m.BackendPrefetch)

	m.PrefetchTasks.Total = families.sumCounter(metricPrefetchTaskTotal)
	m.PrefetchTasks.Failure = families.sumCounter(metricPrefetchTaskFailure)

	families.parseFSOps(&m.FSOpRead, &m.FSOpAll)

	m.CacheReadTotal = families.sumCounter(metricCacheReadTotal)
	m.CacheReadBytes = families.sumCounter(metricCacheReadBytes)
	m.CacheWriteTotal = families.sumCounter(metricCacheWriteTotal)
	m.CacheWriteFailure = families.sumCounter(metricCacheWriteFailure)
	m.CacheWriteBytes = families.sumCounter(metricCacheWriteBytes)
	families.parseCacheBytes(&m.CacheCachedBytes, &m.CacheUncachedBytes)

	return nil
}

// Sub computes the delta between after (m) and before (o).
// Live gauges (running daemons, cache cached/uncached bytes) are kept from after.
func (m *Metrics) Sub(o *Metrics) Metrics {
	snapOps := make(map[string]OpMetrics, len(m.SnapshotOps))
	for op, afterOp := range m.SnapshotOps {
		beforeOp := o.SnapshotOps[op]
		snapOps[op] = afterOp.Sub(&beforeOp)
	}

	return Metrics{
		BootstrapPull:        m.BootstrapPull.Sub(&o.BootstrapPull),
		DaemonStart:          m.DaemonStart.Sub(&o.DaemonStart),
		DaemonUnexpectedExit: subClamped(m.DaemonUnexpectedExit, o.DaemonUnexpectedExit),
		RunningDaemons:       m.RunningDaemons,
		UnresponsiveDaemons:  m.UnresponsiveDaemons,
		SnapshotOps:          snapOps,
		BackendFetchToken:    m.BackendFetchToken.Sub(&o.BackendFetchToken),
		BackendOndemand:      m.BackendOndemand.Sub(&o.BackendOndemand),
		BackendPrefetch:      m.BackendPrefetch.Sub(&o.BackendPrefetch),
		PrefetchTasks:        m.PrefetchTasks.Sub(&o.PrefetchTasks),
		FSOpRead:             m.FSOpRead.Sub(&o.FSOpRead),
		FSOpAll:              m.FSOpAll.Sub(&o.FSOpAll),
		CacheReadTotal:       subClamped(m.CacheReadTotal, o.CacheReadTotal),
		CacheReadBytes:       subClamped(m.CacheReadBytes, o.CacheReadBytes),
		CacheWriteTotal:      subClamped(m.CacheWriteTotal, o.CacheWriteTotal),
		CacheWriteFailure:    subClamped(m.CacheWriteFailure, o.CacheWriteFailure),
		CacheWriteBytes:      subClamped(m.CacheWriteBytes, o.CacheWriteBytes),
		CacheCachedBytes:     m.CacheCachedBytes,
		CacheUncachedBytes:   m.CacheUncachedBytes,
	}
}

// Add merges two Metrics deltas across nodes.
func (m *Metrics) Add(o *Metrics) Metrics {
	snapOps := make(map[string]OpMetrics, len(m.SnapshotOps)+len(o.SnapshotOps))
	maps.Copy(snapOps, m.SnapshotOps)
	for op, v := range o.SnapshotOps {
		cur := snapOps[op]
		snapOps[op] = cur.Add(&v)
	}

	return Metrics{
		BootstrapPull:        m.BootstrapPull.Add(&o.BootstrapPull),
		DaemonStart:          m.DaemonStart.Add(&o.DaemonStart),
		DaemonUnexpectedExit: m.DaemonUnexpectedExit + o.DaemonUnexpectedExit,
		RunningDaemons:       m.RunningDaemons + o.RunningDaemons,
		UnresponsiveDaemons:  m.UnresponsiveDaemons + o.UnresponsiveDaemons,
		SnapshotOps:          snapOps,
		BackendFetchToken:    m.BackendFetchToken.Add(&o.BackendFetchToken),
		BackendOndemand:      m.BackendOndemand.Add(&o.BackendOndemand),
		BackendPrefetch:      m.BackendPrefetch.Add(&o.BackendPrefetch),
		PrefetchTasks:        m.PrefetchTasks.Add(&o.PrefetchTasks),
		FSOpRead:             m.FSOpRead.Add(&o.FSOpRead),
		FSOpAll:              m.FSOpAll.Add(&o.FSOpAll),
		CacheReadTotal:       m.CacheReadTotal + o.CacheReadTotal,
		CacheReadBytes:       m.CacheReadBytes + o.CacheReadBytes,
		CacheWriteTotal:      m.CacheWriteTotal + o.CacheWriteTotal,
		CacheWriteFailure:    m.CacheWriteFailure + o.CacheWriteFailure,
		CacheWriteBytes:      m.CacheWriteBytes + o.CacheWriteBytes,
		CacheCachedBytes:     m.CacheCachedBytes + o.CacheCachedBytes,
		CacheUncachedBytes:   m.CacheUncachedBytes + o.CacheUncachedBytes,
	}
}

// metricFamilies wraps parsed Prometheus metric families to extract Nydus metrics.
type metricFamilies map[string]*dto.MetricFamily

// sumCounter sums all counter series under name.
func (f metricFamilies) sumCounter(name string) uint64 {
	mf := f[name]
	if mf == nil {
		return 0
	}

	var total uint64
	for _, metric := range mf.GetMetric() {
		total += uint64(metric.GetCounter().GetValue())
	}

	return total
}

// sumGauge sums all gauge series under name, clamped at zero.
func (f metricFamilies) sumGauge(name string) uint64 {
	mf := f[name]
	if mf == nil {
		return 0
	}

	var total float64
	for _, metric := range mf.GetMetric() {
		total += metric.GetGauge().GetValue()
	}
	if total < 0 {
		return 0
	}

	return uint64(total)
}

// sumHistogram merges all histogram series under name.
func (f metricFamilies) sumHistogram(name string) Histogram {
	mf := f[name]
	if mf == nil {
		return Histogram{}
	}

	var total Histogram
	for _, metric := range mf.GetMetric() {
		h := f.toHistogram(metric.GetHistogram())
		total = total.Add(&h)
	}

	return total
}

// toHistogram converts a Prometheus DTO histogram into a Histogram value.
func (f metricFamilies) toHistogram(dh *dto.Histogram) Histogram {
	if dh == nil {
		return Histogram{}
	}

	buckets := make([]Bucket, 0, len(dh.GetBucket())+1)
	for _, b := range dh.GetBucket() {
		buckets = append(buckets, Bucket{
			UpperBound: b.GetUpperBound(),
			Count:      b.GetCumulativeCount(),
		})
	}

	return Histogram{
		Count:   dh.GetSampleCount(),
		Sum:     dh.GetSampleSum(),
		Buckets: buckets,
	}
}

// labelValue returns the value of label name on metric, or empty string if absent.
func (f metricFamilies) labelValue(metric *dto.Metric, name string) string {
	for _, l := range metric.GetLabel() {
		if l.GetName() == name {
			return l.GetValue()
		}
	}

	return ""
}

// parseSnapshotOps populates ops keyed by the snapshotter operation label.
func (f metricFamilies) parseSnapshotOps(ops map[string]OpMetrics) {
	if mf := f[metricSnapshotOpTotal]; mf != nil {
		for _, metric := range mf.GetMetric() {
			op := f.labelValue(metric, labelOperation)
			cur := ops[op]
			cur.Counts.Total += uint64(metric.GetCounter().GetValue())
			ops[op] = cur
		}
	}
	if mf := f[metricSnapshotOpFailure]; mf != nil {
		for _, metric := range mf.GetMetric() {
			op := f.labelValue(metric, labelOperation)
			cur := ops[op]
			cur.Counts.Failure += uint64(metric.GetCounter().GetValue())
			ops[op] = cur
		}
	}
	if mf := f[metricSnapshotOpDuration]; mf != nil {
		for _, metric := range mf.GetMetric() {
			op := f.labelValue(metric, labelOperation)
			cur := ops[op]
			h := f.toHistogram(metric.GetHistogram())
			cur.Duration = cur.Duration.Add(&h)
			ops[op] = cur
		}
	}
}

// parseBackendReads populates ondemand and prefetch backend read metrics.
func (f metricFamilies) parseBackendReads(ondemand, prefetch *BackendReadMetrics) {
	target := func(readType string) *BackendReadMetrics {
		switch readType {
		case backendReadTypeOndemand:
			return ondemand
		case backendReadTypePrefetch:
			return prefetch
		default:
			return nil
		}
	}

	if mf := f[metricBackendReadTotal]; mf != nil {
		for _, metric := range mf.GetMetric() {
			if dst := target(f.labelValue(metric, labelType)); dst != nil {
				dst.Op.Counts.Total += uint64(metric.GetCounter().GetValue())
			}
		}
	}
	if mf := f[metricBackendReadFailure]; mf != nil {
		for _, metric := range mf.GetMetric() {
			if dst := target(f.labelValue(metric, labelType)); dst != nil {
				dst.Op.Counts.Failure += uint64(metric.GetCounter().GetValue())
			}
		}
	}
	if mf := f[metricBackendReadBytes]; mf != nil {
		for _, metric := range mf.GetMetric() {
			if dst := target(f.labelValue(metric, labelType)); dst != nil {
				val := uint64(metric.GetCounter().GetValue())
				dst.Bytes += val
				if src := f.labelValue(metric, labelSource); src != "" {
					dst.BySource[src] += val
				}
			}
		}
	}
	if mf := f[metricBackendReadDuration]; mf != nil {
		for _, metric := range mf.GetMetric() {
			if dst := target(f.labelValue(metric, labelType)); dst != nil {
				h := f.toHistogram(metric.GetHistogram())
				dst.Op.Duration = dst.Op.Duration.Add(&h)
			}
		}
	}
}

// parseFSOps populates FUSE read and all-operation metrics.
func (f metricFamilies) parseFSOps(readOp, allOp *OpMetrics) {
	if mf := f[metricFSOpTotal]; mf != nil {
		for _, metric := range mf.GetMetric() {
			val := uint64(metric.GetCounter().GetValue())
			allOp.Counts.Total += val
			if f.labelValue(metric, labelOperation) == fsOpRead {
				readOp.Counts.Total += val
			}
		}
	}
	if mf := f[metricFSOpFailure]; mf != nil {
		for _, metric := range mf.GetMetric() {
			val := uint64(metric.GetCounter().GetValue())
			allOp.Counts.Failure += val
			if f.labelValue(metric, labelOperation) == fsOpRead {
				readOp.Counts.Failure += val
			}
		}
	}
	if mf := f[metricFSOpDuration]; mf != nil {
		for _, metric := range mf.GetMetric() {
			h := f.toHistogram(metric.GetHistogram())
			allOp.Duration = allOp.Duration.Add(&h)
			if f.labelValue(metric, labelOperation) == fsOpRead {
				readOp.Duration = readOp.Duration.Add(&h)
			}
		}
	}
}

// parseCacheBytes extracts cached and uncached byte gauges from nydus_cache_bytes.
func (f metricFamilies) parseCacheBytes(cached, uncached *uint64) {
	mf := f[metricCacheBytes]
	if mf == nil {
		return
	}

	for _, metric := range mf.GetMetric() {
		switch f.labelValue(metric, labelStatus) {
		case cacheStatusCached:
			*cached += uint64(metric.GetGauge().GetValue())
		case cacheStatusUncached:
			*uncached += uint64(metric.GetGauge().GetValue())
		}
	}
}

// subClamped returns a minus b, or zero if b is greater than a.
func subClamped(a, b uint64) uint64 {
	if a < b {
		return 0
	}

	return a - b
}
