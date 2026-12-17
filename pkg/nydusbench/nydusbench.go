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
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/dragonflyoss/perf-tests/pkg/config"
	"github.com/dragonflyoss/perf-tests/pkg/nydus"
	"github.com/dragonflyoss/perf-tests/pkg/util"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

const (
	// prefetchPollInterval is how often waitPrefetch polls /metrics.
	prefetchPollInterval = time.Second

	// prefetchQuietDuration is how long prefetch counters must stay unchanged before waitPrefetch exits early.
	prefetchQuietDuration = 3 * time.Second
)

// NydusBench represents a benchmark runner for Nydus v3 pod startups.
type NydusBench interface {
	// Run launches Nydus v3 pods on the target node(s) and collects lifecycle, containerd and Nydus metrics.
	Run(context.Context) error

	// Cleanup deletes benchmark pods, removes target images, clears Nydus local disk cache and drops page cache.
	Cleanup(context.Context) error
}

// nydusBench implements the NydusBench interface.
type nydusBench struct {
	// config is the configuration of the benchmark.
	config *config.NydusBenchConfig

	// stats stores the benchmark result and prints the report.
	stats Stats
}

// New creates a new Nydus v3 pod startup benchmark runner.
func New(cfg *config.NydusBenchConfig, stats Stats) NydusBench {
	return &nydusBench{config: cfg, stats: stats}
}

// Run launches Nydus v3 pods on the target node(s) and collects lifecycle, containerd and Nydus metrics.
func (b *nydusBench) Run(ctx context.Context) error {
	workloads, err := b.loadWorkloads()
	if err != nil {
		return err
	}

	nodes, err := util.ListReadyNodes(ctx, b.config.NodeSelector)
	if err != nil {
		return err
	}

	images := workloads.Images()
	bindings := workloads.Schedule(nodes)
	nodeImages := bindings.ImagesByNode()
	agentID := b.newID()

	fmt.Printf("Starting node agent pods on %d node(s) ...\n", len(nodes))
	agents, err := b.startNodeAgents(ctx, nodes, agentID, b.config.ContainerdOTelPort > 0)
	if err != nil {
		return err
	}
	defer b.stopNodeAgents(context.WithoutCancel(ctx), agentID)

	before := b.scrapeMetrics(ctx, agents)
	b.resetOTel(ctx, agents)

	runID := b.newID()
	label := runLabel + "=" + runID

	// Keep pods alive through metrics scraping so every active nydus daemon is counted,
	// then delete them on a non-canceled context unless --keep-pods is set.
	defer func() {
		if b.config.KeepPods {
			return
		}

		if err := util.DeletePods(context.WithoutCancel(ctx), b.config.Namespace, label); err != nil {
			logrus.Errorf("failed to delete benchmark pods: %v", err)
		}
	}()

	fmt.Printf("Launching %d pods across %d node(s) ...\n", len(bindings), len(nodes))
	start := time.Now()
	pods, err := b.runPods(ctx, runID, bindings)
	if err != nil {
		return err
	}

	elapsed := time.Since(start)
	fmt.Printf("Started %d/%d pods ready in %s\n", pods.Succeeded(), len(pods), elapsed.Round(time.Millisecond))

	result := &Result{
		Nodes:   nodes,
		Images:  images,
		Pods:    pods,
		Elapsed: elapsed,
	}

	after := b.scrapeMetrics(ctx, agents)
	metrics, sampled := b.diffMetrics(before, after)
	if sampled > 0 {
		result.Sampled = sampled
		result.Metrics = metrics

		if b.config.PrefetchWait > 0 {
			fmt.Printf("Waiting up to %s for background prefetch to settle ...\n", b.config.PrefetchWait)
			afterPrefetch, waited := b.waitPrefetch(ctx, agents, after)
			prefetchMetrics, prefetchSampled := b.diffMetrics(before, afterPrefetch)
			if prefetchSampled > 0 {
				result.PrefetchMetrics = &prefetchMetrics
				result.PrefetchWaited = waited
			}
		}
	}

	if otelStats := b.collectOTel(ctx, agents, nodeImages); otelStats.Enabled {
		result.Containerd = otelStats
	}

	b.stats.SetResult(result)
	return nil
}

// newID returns a short random id for the pods of a run.
func (b *nydusBench) newID() string {
	return uuid.New().String()[:8]
}

// scrapeMetrics collects nydus-snapshotter /metrics snapshots from all node agents concurrently.
func (b *nydusBench) scrapeMetrics(ctx context.Context, agents []*nodeAgent) map[string]*nydus.Metrics {
	results := make([]*nydus.Metrics, len(agents))
	var wg sync.WaitGroup
	for i, agent := range agents {
		wg.Go(func() {
			metrics, err := agent.scrapeMetrics(ctx)
			if err != nil {
				logrus.Warnf("failed to scrape nydus metrics on %s: %v", agent.nodeName, err)
				return
			}

			results[i] = metrics
		})
	}
	wg.Wait()

	out := make(map[string]*nydus.Metrics, len(agents))
	for i, agent := range agents {
		if results[i] != nil {
			out[agent.nodeName] = results[i]
		}
	}

	return out
}

// diffMetrics aggregates per-node metric deltas across nodes that succeeded in both before and after scrapes.
func (b *nydusBench) diffMetrics(before, after map[string]*nydus.Metrics) (nydus.Metrics, int) {
	var total nydus.Metrics
	var n int
	for nodeName, afterMetrics := range after {
		beforeMetrics, ok := before[nodeName]
		if !ok {
			continue
		}

		delta := afterMetrics.Sub(beforeMetrics)
		total = total.Add(&delta)
		n++
	}

	return total, n
}

// resetOTel clears buffered containerd spans on every active node agent.
func (b *nydusBench) resetOTel(ctx context.Context, agents []*nodeAgent) {
	var wg sync.WaitGroup
	for _, agent := range agents {
		wg.Go(func() { agent.resetOTel(ctx) })
	}
	wg.Wait()
}

// collectOTel gathers and classifies containerd OTLP spans from every active node agent.
func (b *nydusBench) collectOTel(ctx context.Context, agents []*nodeAgent, nodeImages map[string][]string) util.ContainerdStats {
	anyActive := false
	for _, agent := range agents {
		if agent.otelActive {
			anyActive = true
			break
		}
	}
	if !anyActive {
		return util.ContainerdStats{}
	}

	perNode := make([]util.ContainerdStats, len(agents))
	var wg sync.WaitGroup
	for i, agent := range agents {
		if !agent.otelActive {
			continue
		}

		wg.Go(func() {
			spans, err := agent.fetchOTelSpans(ctx)
			if err != nil {
				logrus.Warnf("failed to fetch containerd OTel spans on %s: %v", agent.nodeName, err)
				return
			}

			digests := agent.inspectImageDigests(ctx, nodeImages[agent.nodeName])
			perNode[i].Classify(spans, digests)
		})
	}
	wg.Wait()

	var merged util.ContainerdStats
	for i := range perNode {
		merged.Merge(&perNode[i])
	}

	return merged
}

// waitPrefetch waits concurrently across all node agents for background prefetch to settle or PrefetchWait to expire.
func (b *nydusBench) waitPrefetch(ctx context.Context, agents []*nodeAgent, initial map[string]*nydus.Metrics) (map[string]*nydus.Metrics, time.Duration) {
	start := time.Now()
	final := make([]*nydus.Metrics, len(agents))
	var wg sync.WaitGroup
	for i, agent := range agents {
		initialMetrics, ok := initial[agent.nodeName]
		if !ok {
			continue
		}

		wg.Go(func() {
			final[i] = agent.waitPrefetch(ctx, initialMetrics, b.config.PrefetchWait)
		})
	}
	wg.Wait()

	out := make(map[string]*nydus.Metrics, len(agents))
	for i, agent := range agents {
		if final[i] != nil {
			out[agent.nodeName] = final[i]
		}
	}

	return out, time.Since(start)
}
