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

package nydusbench

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dragonflyoss/perf-tests/pkg/nydus"
	"github.com/dragonflyoss/perf-tests/pkg/util"
	humanize "github.com/dustin/go-humanize"
)

var (
	// histogramStats are the latency columns of Prometheus histogram rows.
	histogramStats = []string{"count", "ok%", "avg", "p(50)", "p(90)", "p(95)", "p(99)"}

	// otelStats are the latency columns of containerd OTel rows.
	otelStats = []string{"count", "ok%", "min", "avg", "med", "p(90)", "p(95)", "p(99)", "max"}
)

// Stats represents the statistics of the benchmark.
type Stats interface {
	// SetResult records the result of the benchmark.
	SetResult(*Result)

	// GetResult returns the result of the benchmark, nil before it ran.
	GetResult() *Result

	// PrettyPrint prints the report of the benchmark.
	PrettyPrint() error
}

// stats implements the Stats interface.
type stats struct {
	// result stores the result of the benchmark.
	result *Result
}

// Result represents the startups of the Nydus v3 pods on all target nodes.
type Result struct {
	// Nodes are the target node names benchmarked.
	Nodes []string

	// Images are the deduplicated target images.
	Images []string

	// Pods is the startup sample of every benchmark pod.
	Pods PodSamples

	// Containerd is the containerd pull breakdown read from OTel spans.
	Containerd util.ContainerdStats

	// Metrics is the nydus-snapshotter and daemon metric delta at pod Ready, read from Sampled nodes.
	Metrics nydus.Metrics

	// PrefetchMetrics is the metric delta after PrefetchWait, nil when prefetch wait was skipped.
	PrefetchMetrics *nydus.Metrics

	// PrefetchWaited is the duration waited for background prefetch to settle.
	PrefetchWaited time.Duration

	// Sampled is the number of nodes whose metrics were read before and after the benchmark.
	Sampled int

	// Elapsed is the wall-clock time of the benchmark.
	Elapsed time.Duration
}

// NewStats creates a new Stats instance.
func NewStats() Stats {
	return &stats{}
}

// SetResult records the result of the benchmark.
func (s *stats) SetResult(result *Result) {
	s.result = result
}

// GetResult returns the result of the benchmark, nil before it ran.
func (s *stats) GetResult() *Result {
	return s.result
}

// PrettyPrint prints the report of the benchmark.
func (s *stats) PrettyPrint() error {
	if s.result == nil {
		return errors.New("no result")
	}

	return s.report().Print()
}

// report builds the formatted benchmark report from s.result.
func (s *stats) report() *util.Report {
	result := s.result
	pods := result.Pods
	total, succeeded := len(pods), pods.Succeeded()
	failed := total - succeeded

	nodeText := fmt.Sprintf("across %d nodes", len(result.Nodes))
	if len(result.Nodes) == 1 {
		nodeText = fmt.Sprintf("on 1 node (%s)", result.Nodes[0])
	}

	report := util.NewReport("nydus-bench")
	report.SetLabelWidth(23)
	report.Row("Run", fmt.Sprintf("%d pods %s, %d image(s), %s", total, nodeText, len(result.Images), util.FormatSeconds(result.Elapsed)))
	if len(result.Images) == 1 {
		report.Row("Target", result.Images[0])
	} else if len(result.Images) > 1 {
		report.Row("Targets", fmt.Sprintf("%d images (first: %s)", len(result.Images), result.Images[0]))
	}
	report.Blank()

	podsRow := fmt.Sprintf("%d total, %d succeeded", total, succeeded)
	if cached := pods.AlreadyPresentCount(); cached > 0 {
		podsRow = fmt.Sprintf("%s, %d image cached", podsRow, cached)
	}
	report.Row("Pods", podsRow)
	report.Row("Failed", fmt.Sprintf("%d of %d (%s)", failed, total, util.FormatPercent(failed, total)))
	report.Blank()

	s.addNotedRow(report, "Pod Stages (ms)", util.TrendStats, "")
	if schedules := pods.ScheduleCosts(); len(schedules) > 0 {
		s.addLatencyRow(report, "  1. schedule", schedules, "assign pod to node")
	}
	if setups := pods.PodSetupCosts(); len(setups) > 0 {
		s.addLatencyRow(report, "  2. pod setup", setups, "pause, CNI, volumes")
	}
	if pulls := pods.PullCosts(); len(pulls) > 0 {
		s.addLatencyRow(report, "  3. pull queue", pods.PullWaitCosts(), "kubelet pull queue")
		s.addLatencyRow(report, "  4. image pull", pulls, "token, manifest, config, bootstrap")
	}
	if starts := pods.ContainerStartCosts(); len(starts) > 0 {
		s.addLatencyRow(report, "  5. container start", starts, "FUSE, overlayfs, runc")
	}
	if readiness := pods.ReadinessCosts(); len(readiness) > 0 {
		s.addLatencyRow(report, "  6. readiness", readiness, "app ready, HTTP probe")
	}
	report.Blank()

	s.addNotedRow(report, "Pod Startup (ms)", util.TrendStats, "")
	if starts := pods.StartCosts(); len(starts) > 0 {
		s.addLatencyRow(report, "  container started", starts, "stages 1-5")
	}
	s.addLatencyRow(report, "  pod ready", pods.ReadyCosts(), "stages 1-6")
	report.Blank()

	if result.Containerd.Enabled {
		s.addNotedRow(report, "Containerd (ms)", otelStats, "")
		s.addOTelRow(report, "  1. token fetch", &result.Containerd.Auth)
		s.addOTelRow(report, "  2. manifest head", &result.Containerd.ManifestResolve)
		s.addOTelRow(report, "  3. manifest get", &result.Containerd.ManifestFetch)
		s.addOTelRow(report, "  4. config get", &result.Containerd.Config)
		s.addOTelRow(report, "  5. bootstrap get", &result.Containerd.BootstrapHTTP)
	} else {
		report.Row("Containerd", "OTel tracing disabled or unavailable")
	}
	report.Blank()

	if result.Sampled > 0 {
		s.addMetrics(report)
	} else {
		report.Row("Metrics", fmt.Sprintf("0 of %d nodes read", len(result.Nodes)))
	}
	report.Blank()

	report.Row("Result", util.FormatResult(pods.Passed(), "pod"))
	report.Blank()

	return report
}

// addLatencyRow appends one latency percentile row with a trailing parenthesized action summary.
func (s *stats) addLatencyRow(report *util.Report, label string, sorted []time.Duration, note string) {
	s.addNotedRow(report, label, util.Latencies(sorted), note)
}

// addNotedRow appends one table row of right-aligned cells with an optional trailing parenthesized note.
func (s *stats) addNotedRow(report *util.Report, label string, cells []string, note string) {
	var line strings.Builder
	for _, cell := range cells {
		fmt.Fprintf(&line, " %7s", cell)
	}
	if note != "" {
		fmt.Fprintf(&line, "  (%s)", note)
	}
	report.Row(label, line.String())
}

// addOTelRow appends one containerd OTel latency row to report.
func (s *stats) addOTelRow(report *util.Report, label string, samples *util.PhaseSamples) {
	cells := make([]string, 0, len(otelStats))
	cells = append(cells, fmt.Sprintf("%d", samples.Total), util.FormatPercent(samples.Succeeded, samples.Total))
	cells = append(cells, util.Latencies(samples.SortedCosts())...)
	s.addNotedRow(report, label, cells, "")
}

// addMetrics appends the Nydus Prometheus histogram and summary rows to report.
func (s *stats) addMetrics(report *util.Report) {
	result := s.result
	ready := &result.Metrics
	end := ready
	if result.PrefetchMetrics != nil {
		end = result.PrefetchMetrics
	}

	snapPrepare := ready.SnapshotOps[nydus.SnapshotOpPrepare]
	snapCommit := ready.SnapshotOps[nydus.SnapshotOpCommit]
	snapMounts := ready.SnapshotOps[nydus.SnapshotOpMounts]

	s.addNotedRow(report, "Nydus (ms)", histogramStats, "")
	s.addHistogramRow(report, "  1. snapshot prepare", &snapPrepare, "create snapshot directory")
	s.addHistogramRow(report, "  2. snapshot commit", &snapCommit, "commit image layer")
	s.addHistogramRow(report, "  3. daemon start", &ready.DaemonStart, "nydusd + FUSE mount")
	s.addHistogramRow(report, "  4. snapshot mounts", &snapMounts, "FUSE mountpoint")
	s.addHistogramRow(report, "  5. token fetch", &ready.BackendFetchToken, "registry bearer token")
	s.addHistogramRow(report, "  6. io backend read", &ready.BackendOndemand.Op, "on-demand chunk read")
	s.addHistogramRow(report, "  7. io fuse read", &ready.FSOpRead, "FUSE file data reads")
	s.addHistogramRow(report, "  8. io fuse operations", &ready.FSOpAll, "FUSE read + metadata")
	report.Blank()

	s.addNotedRow(report, "Nydus Prefetch (ms)", histogramStats, "")
	s.addHistogramRow(report, "  startup", &ready.BackendPrefetch.Op, "until all pods ready")
	if result.PrefetchMetrics != nil {
		s.addHistogramRow(report, "  total", &end.BackendPrefetch.Op, "until prefetch done")
	}
	report.Blank()

	prefetchRow := fmt.Sprintf("%d total, %d succeeded (%s)",
		end.PrefetchTasks.Total,
		end.PrefetchTasks.Succeeded(),
		util.FormatPercent(end.PrefetchTasks.Succeeded(), end.PrefetchTasks.Total),
	)
	if result.PrefetchMetrics != nil {
		prefetchRow = fmt.Sprintf("%s, waited %s", prefetchRow, util.FormatSeconds(result.PrefetchWaited))
	}
	report.Row("Prefetch Tasks", prefetchRow)
	report.Row("Backend I/O", fmt.Sprintf("%s on-demand (%s), %s prefetch (%s)",
		humanize.IBytes(end.BackendOndemand.Bytes),
		end.BackendOndemand.FormatSources(),
		humanize.IBytes(end.BackendPrefetch.Bytes),
		end.BackendPrefetch.FormatSources(),
	))

	totalCache := end.CacheCachedBytes + end.CacheUncachedBytes
	report.Row("Local Cache", fmt.Sprintf("%d hits (%s), %d writes (%d failed, %s), %s cached (%s / %s)",
		end.CacheReadTotal,
		humanize.IBytes(end.CacheReadBytes),
		end.CacheWriteTotal,
		end.CacheWriteFailure,
		humanize.IBytes(end.CacheWriteBytes),
		util.FormatPercent(end.CacheCachedBytes, totalCache),
		humanize.IBytes(end.CacheCachedBytes),
		humanize.IBytes(totalCache),
	))
	report.Row("Daemons", fmt.Sprintf("%d running, %d unresponsive, %d unexpected exits",
		end.RunningDaemons, end.UnresponsiveDaemons, end.DaemonUnexpectedExit))
	report.Row("Metrics", fmt.Sprintf("%d of %d nodes read", result.Sampled, len(result.Nodes)))
}

// addHistogramRow appends one Prometheus histogram row with a trailing parenthesized action summary.
func (s *stats) addHistogramRow(report *util.Report, label string, op *nydus.OpMetrics, note string) {
	h := &op.Duration
	cells := []string{
		fmt.Sprintf("%d", op.Counts.Total),
		util.FormatPercent(op.Counts.Succeeded(), op.Counts.Total),
		fmt.Sprintf("%.2f", h.Average()),
		fmt.Sprintf("%.2f", h.Quantile(0.50)),
		fmt.Sprintf("%.2f", h.Quantile(0.90)),
		fmt.Sprintf("%.2f", h.Quantile(0.95)),
		fmt.Sprintf("%.2f", h.Quantile(0.99)),
	}
	s.addNotedRow(report, label, cells, note)
}
