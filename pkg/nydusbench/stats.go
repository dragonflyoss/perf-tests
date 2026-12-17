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
	report.SetLabelWidth(20)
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

	report.Cells("Pod Stages (ms)", util.TrendStats)
	if schedules := pods.ScheduleCosts(); len(schedules) > 0 {
		s.addLatencyRow(report, "  1. schedule", schedules, "kube-scheduler bind")
	}
	if setups := pods.PodSetupCosts(); len(setups) > 0 {
		s.addLatencyRow(report, "  2. pod setup", setups, "pause, CNI, volumes")
	}
	if pulls := pods.PullCosts(); len(pulls) > 0 {
		s.addLatencyRow(report, "  3. pull queue", pods.PullWaitCosts(), "kubelet pull queue")
		s.addLatencyRow(report, "  4. image pull", pulls, "token/manifest/bootstrap")
	}
	if starts := pods.ContainerStartCosts(); len(starts) > 0 {
		s.addLatencyRow(report, "  5. container start", starts, "nydus mount, shim, runc")
	}
	if readiness := pods.ReadinessCosts(); len(readiness) > 0 {
		s.addLatencyRow(report, "  6. readiness", readiness, "app init, readinessProbe")
	}
	report.Blank()

	report.Cells("Pod Startup (ms)", util.TrendStats)
	if starts := pods.StartCosts(); len(starts) > 0 {
		s.addLatencyRow(report, "  container started", starts, "stages 1-5")
	}
	s.addLatencyRow(report, "  pod ready", pods.ReadyCosts(), "stages 1-6")
	report.Blank()

	if result.Containerd.Enabled {
		report.Cells("Containerd (ms)", otelStats)
		s.addOTelRow(report, "  token fetch", &result.Containerd.Auth)
		s.addOTelRow(report, "  manifest head", &result.Containerd.ManifestResolve)
		s.addOTelRow(report, "  manifest get", &result.Containerd.ManifestFetch)
		s.addOTelRow(report, "  config", &result.Containerd.Config)
		s.addOTelRow(report, "  bootstrap", &result.Containerd.BootstrapHTTP)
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
	var line strings.Builder
	for _, cell := range util.Latencies(sorted) {
		fmt.Fprintf(&line, " %9s", cell)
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
	report.Cells(label, cells)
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

	report.Cells("Nydus (ms)", histogramStats)
	s.addHistogramRow(report, "  bootstrap pull", &ready.BootstrapPull)
	s.addHistogramRow(report, "  daemon start", &ready.DaemonStart)
	s.addHistogramRow(report, "  snapshot prepare", &snapPrepare)
	s.addHistogramRow(report, "  snapshot commit", &snapCommit)
	s.addHistogramRow(report, "  snapshot mounts", &snapMounts)
	s.addHistogramRow(report, "  token fetch", &ready.BackendFetchToken)
	s.addHistogramRow(report, "  io backend read", &ready.BackendOndemand.Op)
	s.addHistogramRow(report, "  io fuse read", &ready.FSOpRead)
	s.addHistogramRow(report, "  io fuse all", &ready.FSOpAll)
	s.addHistogramRow(report, "  prefetch ready", &ready.BackendPrefetch.Op)
	if result.PrefetchMetrics != nil {
		s.addHistogramRow(report, "  prefetch end", &end.BackendPrefetch.Op)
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
	report.Row("Backend I/O", fmt.Sprintf("%s ondemand (%s), %s prefetch (%s)",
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

// addHistogramRow appends one Prometheus histogram row to report.
func (s *stats) addHistogramRow(report *util.Report, label string, op *nydus.OpMetrics) {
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
	report.Cells(label, cells)
}
