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
	"strings"
	"testing"
	"time"

	"github.com/dragonflyoss/perf-tests/pkg/nydus"
	"github.com/dragonflyoss/perf-tests/pkg/util"
)

func TestStats_PrettyPrint(t *testing.T) {
	s := NewStats()
	if s.GetResult() != nil {
		t.Fatal("GetResult() = non-nil before run, want nil")
	}
	if err := s.PrettyPrint(); err == nil {
		t.Fatal("PrettyPrint() expected error without result")
	}

	tests := []struct {
		name     string
		result   *Result
		contains []string
	}{
		{
			name: "single node cold run with otel and prefetch",
			result: &Result{
				Nodes:   []string{"worker-1"},
				Images:  []string{"registry.example.com/bench/nginx:1.27-nydus-v3"},
				Sampled: 1,
				Elapsed: 5 * time.Second,
				Pods: PodSamples{
					{
						Name:               "nydus-bench-a-0",
						Node:               "worker-1",
						Image:              "registry.example.com/bench/nginx:1.27-nydus-v3",
						HasSchedule:        true,
						ScheduleCost:       20 * time.Millisecond,
						HasPodSetup:        true,
						PodSetupCost:       100 * time.Millisecond,
						HasPull:            true,
						PullCost:           200 * time.Millisecond,
						PullWaitCost:       100 * time.Millisecond,
						HasStart:           true,
						StartCost:          670 * time.Millisecond,
						ContainerStartCost: 250 * time.Millisecond,
						ReadinessCost:      130 * time.Millisecond,
						ReadyCost:          800 * time.Millisecond,
					},
				},
				Containerd: util.ContainerdStats{
					Enabled:         true,
					Auth:            util.PhaseSamples{Total: 1, Succeeded: 1, Costs: []time.Duration{40 * time.Millisecond}},
					ManifestResolve: util.PhaseSamples{Total: 1, Succeeded: 1, Costs: []time.Duration{15 * time.Millisecond}},
					ManifestFetch:   util.PhaseSamples{Total: 1, Succeeded: 1, Costs: []time.Duration{25 * time.Millisecond}},
					Config:          util.PhaseSamples{Total: 1, Succeeded: 1, Costs: []time.Duration{18 * time.Millisecond}},
					BootstrapHTTP:   util.PhaseSamples{Total: 1, Succeeded: 1, Costs: []time.Duration{80 * time.Millisecond}},
				},
				Metrics: nydus.Metrics{
					BootstrapPull:   nydus.OpMetrics{Counts: nydus.CounterPair{Total: 1}, Duration: nydus.Histogram{Count: 1, Sum: 120, Buckets: []nydus.Bucket{{UpperBound: 200, Count: 1}}}},
					SnapshotOps:     map[string]nydus.OpMetrics{nydus.SnapshotOpPrepare: {Counts: nydus.CounterPair{Total: 3}}},
					BackendOndemand: nydus.BackendReadMetrics{Op: nydus.OpMetrics{Counts: nydus.CounterPair{Total: 10}}, Bytes: 1 << 20, BySource: map[string]uint64{"http": 1 << 20}},
					BackendPrefetch: nydus.BackendReadMetrics{Op: nydus.OpMetrics{Counts: nydus.CounterPair{Total: 20}}, Bytes: 4 << 20, BySource: map[string]uint64{"http": 4 << 20}},
				},
				PrefetchMetrics: &nydus.Metrics{
					PrefetchTasks:      nydus.CounterPair{Total: 2},
					BackendOndemand:    nydus.BackendReadMetrics{Bytes: 1 << 20, BySource: map[string]uint64{"http": 1 << 20}},
					BackendPrefetch:    nydus.BackendReadMetrics{Op: nydus.OpMetrics{Counts: nydus.CounterPair{Total: 50}}, Bytes: 16 << 20, BySource: map[string]uint64{"http": 16 << 20}},
					CacheCachedBytes:   16 << 20,
					CacheUncachedBytes: 4 << 20,
					RunningDaemons:     1,
				},
				PrefetchWaited: 10 * time.Second,
			},
			contains: []string{"nydus-bench", "1 node (worker-1)", "1 total, 1 succeeded", "0 of 1 (0.00%)", "Pod Stages (ms)", "1. schedule", "(assign pod to node)", "2. pod setup", "3. pull queue", "4. image pull", "(token, manifest, config, bootstrap)", "5. container start", "(FUSE, overlayfs, runc)", "6. readiness", "(app ready, HTTP probe)", "Pod Startup (ms)", "container started", "(stages 1-5)", "pod ready", "(stages 1-6)", "Containerd (ms)", "1. token fetch", "4. config get", "5. bootstrap get", "Nydus (ms)", "1. snapshot prepare", "(create snapshot directory)", "2. snapshot commit", "3. daemon start", "(nydusd + FUSE mount)", "4. snapshot mounts", "(FUSE mountpoint)", "5. token fetch", "6. io backend read", "(on-demand chunk read)", "7. io fuse read", "8. io fuse operations", "Nydus Prefetch (ms)", "startup", "(until all pods ready)", "total", "(until prefetch done)", "waited 10.0s", "on-demand", "1 of 1 nodes read", "PASSED"},
		},
		{
			name: "multi node local cache hit run",
			result: &Result{
				Nodes:   []string{"worker-1", "worker-2"},
				Images:  []string{"registry.example.com/bench/nginx:1.27-nydus-v3", "registry.example.com/bench/httpd:2.4-nydus-v3"},
				Sampled: 2,
				Elapsed: 2 * time.Second,
				Pods: PodSamples{
					{Name: "p-0", Node: "worker-1", AlreadyPresent: true, HasPull: true, HasStart: true, StartCost: 180 * time.Millisecond, ContainerStartCost: 180 * time.Millisecond, ReadinessCost: 170 * time.Millisecond, ReadyCost: 350 * time.Millisecond},
					{Name: "p-1", Node: "worker-2", AlreadyPresent: true, HasPull: true, HasStart: true, StartCost: 190 * time.Millisecond, ContainerStartCost: 190 * time.Millisecond, ReadinessCost: 180 * time.Millisecond, ReadyCost: 370 * time.Millisecond},
				},
				Metrics: nydus.Metrics{
					CacheReadTotal:   256,
					CacheReadBytes:   16 << 20,
					CacheCachedBytes: 32 << 20,
					RunningDaemons:   4,
				},
			},
			contains: []string{"across 2 nodes", "2 image(s)", "2 total, 2 succeeded, 2 image cached", "0 of 2 (0.00%)", "256 hits", "2 of 2 nodes read", "PASSED"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s.SetResult(tc.result)
			if err := s.PrettyPrint(); err != nil {
				t.Fatalf("PrettyPrint() error = %v", err)
			}

			out := s.(*stats).report().String()
			for _, want := range tc.contains {
				if !strings.Contains(out, want) {
					t.Errorf("report missing %q:\n%s", want, out)
				}
			}
		})
	}
}
