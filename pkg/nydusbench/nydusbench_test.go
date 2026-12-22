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
	"testing"

	"github.com/dragonflyoss/perf-tests/pkg/nydus"
)

func TestNydusBench_DiffMetrics(t *testing.T) {
	tests := []struct {
		name        string
		before      map[string]*nydus.Metrics
		after       map[string]*nydus.Metrics
		wantSampled int
		wantPulls   uint64
		wantDaemons uint64
	}{
		{
			name: "aggregates deltas across all nodes present in both snapshots",
			before: map[string]*nydus.Metrics{
				"worker-1": {BootstrapPull: nydus.OpMetrics{Counts: nydus.CounterPair{Total: 1}}, RunningDaemons: 1},
				"worker-2": {BootstrapPull: nydus.OpMetrics{Counts: nydus.CounterPair{Total: 2}}, RunningDaemons: 2},
			},
			after: map[string]*nydus.Metrics{
				"worker-1": {BootstrapPull: nydus.OpMetrics{Counts: nydus.CounterPair{Total: 4}}, RunningDaemons: 3},
				"worker-2": {BootstrapPull: nydus.OpMetrics{Counts: nydus.CounterPair{Total: 7}}, RunningDaemons: 5},
			},
			wantSampled: 2,
			wantPulls:   8,
			wantDaemons: 8,
		},
		{
			name: "skips nodes missing from before or after",
			before: map[string]*nydus.Metrics{
				"worker-1": {BootstrapPull: nydus.OpMetrics{Counts: nydus.CounterPair{Total: 1}}},
				"worker-2": {BootstrapPull: nydus.OpMetrics{Counts: nydus.CounterPair{Total: 2}}},
			},
			after: map[string]*nydus.Metrics{
				"worker-1": {BootstrapPull: nydus.OpMetrics{Counts: nydus.CounterPair{Total: 5}}, RunningDaemons: 2},
				"worker-3": {BootstrapPull: nydus.OpMetrics{Counts: nydus.CounterPair{Total: 9}}, RunningDaemons: 4},
			},
			wantSampled: 1,
			wantPulls:   4,
			wantDaemons: 2,
		},
		{
			name:        "empty snapshots return zero",
			before:      map[string]*nydus.Metrics{},
			after:       map[string]*nydus.Metrics{},
			wantSampled: 0,
		},
	}

	bench := &nydusBench{}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, sampled := bench.diffMetrics(tc.before, tc.after)
			if sampled != tc.wantSampled || got.BootstrapPull.Counts.Total != tc.wantPulls || got.RunningDaemons != tc.wantDaemons {
				t.Errorf("diffMetrics() = (pulls=%d daemons=%d sampled=%d), want (%d %d %d)",
					got.BootstrapPull.Counts.Total, got.RunningDaemons, sampled, tc.wantPulls, tc.wantDaemons, tc.wantSampled)
			}
		})
	}
}
