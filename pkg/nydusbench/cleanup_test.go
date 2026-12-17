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

func TestCleanupSummary_Add(t *testing.T) {
	tests := []struct {
		name  string
		base  CleanupSummary
		other CleanupSummary
		want  CleanupSummary
	}{
		{
			name: "sums node counters and merges boolean flags",
			base: CleanupSummary{
				ImagesRemoved: 1,
				CacheEvicted: nydus.CacheEvictSummary{
					EvictedBlobs: 3,
					EvictedBytes: 1024,
					SkippedBlobs: 1,
				},
				PageCacheDropped: true,
			},
			other: CleanupSummary{
				ImagesRemoved: 2,
				CacheEvicted: nydus.CacheEvictSummary{
					EvictedBlobs: 4,
					EvictedBytes: 2048,
					SkippedBlobs: 2,
				},
				DragonflyPeerCleaned:     true,
				DragonflySeedPeerCleaned: true,
			},
			want: CleanupSummary{
				ImagesRemoved: 3,
				CacheEvicted: nydus.CacheEvictSummary{
					EvictedBlobs: 7,
					EvictedBytes: 3072,
					SkippedBlobs: 3,
				},
				PageCacheDropped:         true,
				DragonflyPeerCleaned:     true,
				DragonflySeedPeerCleaned: true,
			},
		},
		{
			name:  "zero summaries remain zero",
			base:  CleanupSummary{},
			other: CleanupSummary{},
			want:  CleanupSummary{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.base
			got.Add(tc.other)
			if got != tc.want {
				t.Errorf("Add() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
