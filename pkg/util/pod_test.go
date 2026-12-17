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

package util

import (
	"context"
	"encoding/json"
	"testing"
)

func TestDecodePod(t *testing.T) {
	data := `{"metadata":{"name":"a","uid":"u1","creationTimestamp":"2026-09-10T12:00:00Z"},"spec":{"nodeName":"node-1"},
		"status":{"phase":"Pending","containerStatuses":[{"state":{"waiting":{"reason":"ErrImagePull","message":"not found"}}}]}}`

	var p Pod
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		t.Fatalf("unmarshal pod: %v", err)
	}

	if p.Metadata.Name != "a" || p.Metadata.UID != "u1" || p.Spec.NodeName != "node-1" || p.Status.Phase != "Pending" {
		t.Fatalf("unexpected pod: %+v", p)
	}

	if len(p.Status.ContainerStatuses) != 1 || p.Status.ContainerStatuses[0].State.Waiting.Reason != "ErrImagePull" {
		t.Fatalf("unexpected container statuses: %+v", p.Status.ContainerStatuses)
	}
}

func TestPodCreator_Create(t *testing.T) {
	tests := []struct {
		name string
		pods []any
	}{
		{
			name: "nil pods returns nil",
			pods: nil,
		},
		{
			name: "empty pods returns nil",
			pods: []any{},
		},
	}

	creator := NewPodCreator()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := creator.Create(context.Background(), tc.pods); err != nil {
				t.Fatalf("Create() error = %v", err)
			}
		})
	}
}

func TestPodCreator_SplitBatches(t *testing.T) {
	tests := []struct {
		name         string
		count        int
		minBatchSize int
		maxWorkers   int
		wantBatches  int
	}{
		{
			name:         "empty slice returns nil",
			count:        0,
			minBatchSize: 10,
			maxWorkers:   32,
			wantBatches:  0,
		},
		{
			name:         "zero limits fall back to single batch",
			count:        25,
			minBatchSize: 0,
			maxWorkers:   0,
			wantBatches:  1,
		},
		{
			name:         "small batch stays single worker",
			count:        8,
			minBatchSize: 10,
			maxWorkers:   32,
			wantBatches:  1,
		},
		{
			name:         "fifty pods split into five balanced batches",
			count:        50,
			minBatchSize: 10,
			maxWorkers:   32,
			wantBatches:  5,
		},
		{
			name:         "five hundred pods cap at max workers",
			count:        500,
			minBatchSize: 10,
			maxWorkers:   32,
			wantBatches:  32,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pods := make([]any, tc.count)
			for i := range pods {
				pods[i] = i
			}

			creator := &podCreator{minBatchSize: tc.minBatchSize, maxWorkers: tc.maxWorkers}
			got := creator.splitBatches(pods)
			if len(got) != tc.wantBatches {
				t.Fatalf("len(splitBatches()) = %d, want %d", len(got), tc.wantBatches)
			}

			seen := 0
			for i, b := range got {
				if len(b) == 0 {
					t.Fatalf("batch %d is empty", i)
				}
				for _, v := range b {
					if v.(int) != seen {
						t.Fatalf("batch %d element = %v, want %d", i, v, seen)
					}
					seen++
				}
			}
			if seen != tc.count {
				t.Fatalf("total elements = %d, want %d", seen, tc.count)
			}
		})
	}
}
