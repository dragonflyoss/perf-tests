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
	"math"
	"testing"
)

func TestMetrics_ParseAndSub(t *testing.T) {
	const beforeRaw = `
# TYPE nydus_snapshotter_bootstrap_pull_total counter
nydus_snapshotter_bootstrap_pull_total 1
# TYPE nydus_snapshotter_bootstrap_pull_failure_total counter
nydus_snapshotter_bootstrap_pull_failure_total 0
# TYPE nydus_snapshotter_bootstrap_pull_duration_milliseconds histogram
nydus_snapshotter_bootstrap_pull_duration_milliseconds_bucket{le="50"} 0
nydus_snapshotter_bootstrap_pull_duration_milliseconds_bucket{le="100"} 1
nydus_snapshotter_bootstrap_pull_duration_milliseconds_bucket{le="200"} 1
nydus_snapshotter_bootstrap_pull_duration_milliseconds_bucket{le="+Inf"} 1
nydus_snapshotter_bootstrap_pull_duration_milliseconds_sum 80
nydus_snapshotter_bootstrap_pull_duration_milliseconds_count 1
# TYPE nydus_snapshotter_snapshot_operation_total counter
nydus_snapshotter_snapshot_operation_total{operation="prepare"} 2
# TYPE nydus_snapshotter_snapshot_operation_failure_total counter
nydus_snapshotter_snapshot_operation_failure_total{operation="prepare"} 0
# TYPE nydus_snapshotter_snapshot_operation_duration_milliseconds histogram
nydus_snapshotter_snapshot_operation_duration_milliseconds_bucket{operation="prepare",le="10"} 2
nydus_snapshotter_snapshot_operation_duration_milliseconds_bucket{operation="prepare",le="+Inf"} 2
nydus_snapshotter_snapshot_operation_duration_milliseconds_sum{operation="prepare"} 8
nydus_snapshotter_snapshot_operation_duration_milliseconds_count{operation="prepare"} 2
# TYPE nydus_backend_fetch_token_total counter
nydus_backend_fetch_token_total 1
# TYPE nydus_backend_fetch_token_failure_total counter
nydus_backend_fetch_token_failure_total 0
# TYPE nydus_backend_read_total counter
nydus_backend_read_total{source="http",type="ondemand"} 2
nydus_backend_read_total{source="http",type="prefetch"} 5
# TYPE nydus_backend_read_failure_total counter
nydus_backend_read_failure_total{source="http",type="ondemand"} 0
nydus_backend_read_failure_total{source="http",type="prefetch"} 0
# TYPE nydus_backend_read_bytes_total counter
nydus_backend_read_bytes_total{source="http",type="ondemand"} 1000
nydus_backend_read_bytes_total{source="http",type="prefetch"} 5000
# TYPE nydus_backend_read_duration_milliseconds histogram
nydus_backend_read_duration_milliseconds_bucket{source="http",type="ondemand",le="10"} 1
nydus_backend_read_duration_milliseconds_bucket{source="http",type="ondemand",le="50"} 2
nydus_backend_read_duration_milliseconds_bucket{source="http",type="ondemand",le="+Inf"} 2
nydus_backend_read_duration_milliseconds_sum 40
nydus_backend_read_duration_milliseconds_count 2
`

	const afterRaw = `
# TYPE nydus_snapshotter_bootstrap_pull_total counter
nydus_snapshotter_bootstrap_pull_total 3
# TYPE nydus_snapshotter_bootstrap_pull_failure_total counter
nydus_snapshotter_bootstrap_pull_failure_total 0
# TYPE nydus_snapshotter_bootstrap_pull_duration_milliseconds histogram
nydus_snapshotter_bootstrap_pull_duration_milliseconds_bucket{le="50"} 0
nydus_snapshotter_bootstrap_pull_duration_milliseconds_bucket{le="100"} 2
nydus_snapshotter_bootstrap_pull_duration_milliseconds_bucket{le="200"} 3
nydus_snapshotter_bootstrap_pull_duration_milliseconds_bucket{le="+Inf"} 3
nydus_snapshotter_bootstrap_pull_duration_milliseconds_sum 320
nydus_snapshotter_bootstrap_pull_duration_milliseconds_count 3
# TYPE nydus_snapshotter_daemon_start_total counter
nydus_snapshotter_daemon_start_total 2
# TYPE nydus_snapshotter_running_daemons gauge
nydus_snapshotter_running_daemons 2
# TYPE nydus_snapshotter_snapshot_operation_total counter
nydus_snapshotter_snapshot_operation_total{operation="prepare"} 8
nydus_snapshotter_snapshot_operation_total{operation="commit"} 2
# TYPE nydus_snapshotter_snapshot_operation_failure_total counter
nydus_snapshotter_snapshot_operation_failure_total{operation="prepare"} 1
# TYPE nydus_snapshotter_snapshot_operation_duration_milliseconds histogram
nydus_snapshotter_snapshot_operation_duration_milliseconds_bucket{operation="prepare",le="10"} 7
nydus_snapshotter_snapshot_operation_duration_milliseconds_bucket{operation="prepare",le="+Inf"} 7
nydus_snapshotter_snapshot_operation_duration_milliseconds_sum{operation="prepare"} 28
nydus_snapshotter_snapshot_operation_duration_milliseconds_count{operation="prepare"} 7
# TYPE nydus_backend_fetch_token_total counter
nydus_backend_fetch_token_total 3
# TYPE nydus_backend_fetch_token_failure_total counter
nydus_backend_fetch_token_failure_total 1
# TYPE nydus_backend_read_total counter
nydus_backend_read_total{source="http",type="ondemand"} 12
nydus_backend_read_total{source="http",type="prefetch"} 25
# TYPE nydus_backend_read_failure_total counter
nydus_backend_read_failure_total{source="http",type="ondemand"} 1
nydus_backend_read_failure_total{source="http",type="prefetch"} 0
# TYPE nydus_backend_read_bytes_total counter
nydus_backend_read_bytes_total{source="http",type="ondemand"} 11000
nydus_backend_read_bytes_total{source="http",type="prefetch"} 55000
# TYPE nydus_backend_read_duration_milliseconds histogram
nydus_backend_read_duration_milliseconds_bucket{source="http",type="ondemand",le="10"} 5
nydus_backend_read_duration_milliseconds_bucket{source="http",type="ondemand",le="50"} 10
nydus_backend_read_duration_milliseconds_bucket{source="http",type="ondemand",le="+Inf"} 11
nydus_backend_read_duration_milliseconds_sum 265
nydus_backend_read_duration_milliseconds_count 11
# TYPE nydus_storage_prefetch_task_total counter
nydus_storage_prefetch_task_total 4
# TYPE nydus_cache_bytes gauge
nydus_cache_bytes{status="cached"} 8000
nydus_cache_bytes{status="uncached"} 2000
# TYPE nydus_fs_op_total counter
nydus_fs_op_total{operation="read"} 100
nydus_fs_op_total{operation="lookup"} 50
# TYPE nydus_fs_op_failure_total counter
nydus_fs_op_failure_total{operation="read"} 2
nydus_fs_op_failure_total{operation="lookup"} 1
# TYPE nydus_fs_op_duration_milliseconds histogram
nydus_fs_op_duration_milliseconds_bucket{operation="read",le="5"} 98
nydus_fs_op_duration_milliseconds_bucket{operation="read",le="+Inf"} 98
nydus_fs_op_duration_milliseconds_sum{operation="read"} 196
nydus_fs_op_duration_milliseconds_count{operation="read"} 98
`

	tests := []struct {
		name    string
		before  string
		after   string
		wantErr bool
		check   func(*testing.T, *Metrics)
	}{
		{
			name:   "normal delta across counters histograms and gauges",
			before: beforeRaw,
			after:  afterRaw,
			check: func(t *testing.T, delta *Metrics) {
				if delta.BootstrapPull.Counts.Total != 2 || delta.BootstrapPull.Counts.Succeeded() != 2 {
					t.Errorf("BootstrapPull counts = %+v, want total=2 ok=2", delta.BootstrapPull.Counts)
				}
				if avg := delta.BootstrapPull.Duration.Average(); math.Abs(avg-120) > 0.01 {
					t.Errorf("BootstrapPull avg = %.2f, want 120.00", avg)
				}
				prep := delta.SnapshotOps[SnapshotOpPrepare]
				if prep.Counts.Total != 6 || prep.Counts.Failure != 1 || prep.Duration.Count != 5 || math.Abs(prep.Duration.Average()-4) > 0.01 {
					t.Errorf("SnapshotOps[prepare] = %+v, want total=6 fail=1 count=5 avg=4", prep)
				}
				if delta.SnapshotOps[SnapshotOpCommit].Counts.Total != 2 {
					t.Errorf("SnapshotOps[commit] = %+v, want total=2", delta.SnapshotOps[SnapshotOpCommit])
				}
				if delta.BackendFetchToken.Counts.Total != 2 || delta.BackendFetchToken.Counts.Failure != 1 {
					t.Errorf("BackendFetchToken = %+v, want total=2 fail=1", delta.BackendFetchToken.Counts)
				}
				if delta.BackendOndemand.Op.Counts.Total != 10 || delta.BackendOndemand.Op.Counts.Failure != 1 {
					t.Errorf("BackendOndemand = %+v, want total=10 fail=1", delta.BackendOndemand.Op.Counts)
				}
				if delta.BackendOndemand.Bytes != 10000 || delta.BackendPrefetch.Bytes != 50000 {
					t.Errorf("bytes ondemand=%d prefetch=%d, want 10000/50000", delta.BackendOndemand.Bytes, delta.BackendPrefetch.Bytes)
				}
				if delta.FSOpRead.Counts.Total != 100 || delta.FSOpRead.Counts.Failure != 2 || delta.FSOpAll.Counts.Total != 150 || delta.FSOpAll.Counts.Failure != 3 {
					t.Errorf("FSOp read=%+v all=%+v", delta.FSOpRead.Counts, delta.FSOpAll.Counts)
				}
				if delta.FSOpRead.Duration.Count != 98 || delta.FSOpAll.Duration.Count != 98 {
					t.Errorf("FSOp duration counts read=%d all=%d, want 98", delta.FSOpRead.Duration.Count, delta.FSOpAll.Duration.Count)
				}
				if delta.CacheCachedBytes != 8000 || delta.CacheUncachedBytes != 2000 || delta.RunningDaemons != 2 {
					t.Errorf("gauges cached=%d uncached=%d daemons=%d", delta.CacheCachedBytes, delta.CacheUncachedBytes, delta.RunningDaemons)
				}
			},
		},
		{
			name:   "counter reset clamps counters and keeps post-restart histogram",
			before: afterRaw,
			after:  beforeRaw,
			check: func(t *testing.T, delta *Metrics) {
				if delta.BootstrapPull.Counts.Total != 0 || delta.BackendOndemand.Bytes != 0 {
					t.Errorf("expected clamped zero counters, got pull=%+v bytes=%d", delta.BootstrapPull.Counts, delta.BackendOndemand.Bytes)
				}
				if delta.BootstrapPull.Duration.Count != 1 || delta.BootstrapPull.Duration.Sum != 80 {
					t.Errorf("restarted histogram = %+v, want count=1 sum=80", delta.BootstrapPull.Duration)
				}
			},
		},
		{
			name:    "invalid prometheus exposition returns error",
			before:  "not valid prometheus\n# TYPE broken\n",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var before, after Metrics
			err := before.Parse([]byte(tc.before))
			if tc.wantErr {
				if err == nil {
					t.Fatal("Parse() = nil, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("before.Parse() error = %v", err)
			}
			if err := after.Parse([]byte(tc.after)); err != nil {
				t.Fatalf("after.Parse() error = %v", err)
			}

			delta := after.Sub(&before)
			tc.check(t, &delta)
		})
	}
}

func TestMetrics_Add(t *testing.T) {
	a := Metrics{
		BootstrapPull: OpMetrics{
			Counts:   CounterPair{Total: 2, Failure: 1},
			Duration: Histogram{Count: 1, Sum: 100, Buckets: []Bucket{{UpperBound: 100, Count: 1}, {UpperBound: 200, Count: 1}}},
		},
		RunningDaemons:     3,
		CacheCachedBytes:   1024,
		CacheUncachedBytes: 512,
		SnapshotOps: map[string]OpMetrics{
			SnapshotOpPrepare: {Counts: CounterPair{Total: 3}},
		},
		BackendOndemand: BackendReadMetrics{
			Op:       OpMetrics{Counts: CounterPair{Total: 4}},
			Bytes:    2048,
			BySource: map[string]uint64{"http": 2048},
		},
	}
	b := Metrics{
		BootstrapPull: OpMetrics{
			Counts:   CounterPair{Total: 3},
			Duration: Histogram{Count: 3, Sum: 450, Buckets: []Bucket{{UpperBound: 100, Count: 1}, {UpperBound: 200, Count: 3}}},
		},
		RunningDaemons:     2,
		CacheCachedBytes:   2048,
		CacheUncachedBytes: 256,
		SnapshotOps: map[string]OpMetrics{
			SnapshotOpPrepare: {Counts: CounterPair{Total: 2}},
			SnapshotOpCommit:  {Counts: CounterPair{Total: 1}},
		},
		BackendOndemand: BackendReadMetrics{
			Op:       OpMetrics{Counts: CounterPair{Total: 6}},
			Bytes:    3072,
			BySource: map[string]uint64{"http": 1024, "p2p": 2048},
		},
	}

	got := a.Add(&b)
	if got.BootstrapPull.Counts.Total != 5 || got.BootstrapPull.Counts.Failure != 1 || got.BootstrapPull.Duration.Count != 4 || got.BootstrapPull.Duration.Sum != 550 {
		t.Errorf("BootstrapPull = %+v, want total=5 fail=1 count=4 sum=550", got.BootstrapPull)
	}
	if len(got.BootstrapPull.Duration.Buckets) != 2 || got.BootstrapPull.Duration.Buckets[0].Count != 2 || got.BootstrapPull.Duration.Buckets[1].Count != 4 {
		t.Errorf("Buckets = %+v, want [2, 4]", got.BootstrapPull.Duration.Buckets)
	}
	if got.SnapshotOps[SnapshotOpPrepare].Counts.Total != 5 || got.SnapshotOps[SnapshotOpCommit].Counts.Total != 1 {
		t.Errorf("SnapshotOps = %+v", got.SnapshotOps)
	}
	if got.BackendOndemand.Bytes != 5120 || got.BackendOndemand.BySource["http"] != 3072 || got.BackendOndemand.BySource["p2p"] != 2048 {
		t.Errorf("BackendOndemand = %+v", got.BackendOndemand)
	}
	if got.RunningDaemons != 5 || got.CacheCachedBytes != 3072 || got.CacheUncachedBytes != 768 {
		t.Errorf("gauges daemons=%d cached=%d uncached=%d, want 5/3072/768", got.RunningDaemons, got.CacheCachedBytes, got.CacheUncachedBytes)
	}
}

func TestBackendReadMetrics_FormatSources(t *testing.T) {
	tests := []struct {
		name     string
		bySource map[string]uint64
		want     string
	}{
		{name: "empty", bySource: nil, want: "none"},
		{name: "single source", bySource: map[string]uint64{"http": 1024}, want: "http: 1.0 KiB"},
		{name: "multiple sources sorted", bySource: map[string]uint64{"p2p": 2 << 20, "http": 1 << 20}, want: "http: 1.0 MiB, p2p: 2.0 MiB"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := BackendReadMetrics{BySource: tc.bySource}
			if got := m.FormatSources(); got != tc.want {
				t.Errorf("FormatSources() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestHistogram_Quantile(t *testing.T) {
	h := Histogram{
		Count: 10,
		Sum:   250,
		Buckets: []Bucket{
			{UpperBound: 10, Count: 2},
			{UpperBound: 50, Count: 8},
			{UpperBound: 100, Count: 10},
			{UpperBound: math.Inf(1), Count: 10},
		},
	}

	tests := []struct {
		name string
		hist Histogram
		q    float64
		want float64
	}{
		{name: "empty histogram", hist: Histogram{}, q: 0.95, want: 0},
		{name: "p0 returns zero", hist: h, q: 0, want: 0},
		{name: "p50 linear interpolation", hist: h, q: 0.50, want: 30.0},
		{name: "p90 linear interpolation", hist: h, q: 0.90, want: 75.0},
		{name: "p100 clamps to highest finite bound", hist: h, q: 1.0, want: 100.0},
		{
			name: "overflow into +Inf clamps to last finite bound",
			hist: Histogram{
				Count:   4,
				Sum:     500,
				Buckets: []Bucket{{UpperBound: 50, Count: 2}, {UpperBound: math.Inf(1), Count: 4}},
			},
			q:    0.90,
			want: 50.0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.hist.Quantile(tc.q); math.Abs(got-tc.want) > 0.01 {
				t.Errorf("Quantile(%.2f) = %.2f, want %.2f", tc.q, got, tc.want)
			}
		})
	}
}
