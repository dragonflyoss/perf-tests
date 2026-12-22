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
	"slices"
	"testing"
)

func TestSelectReadyNodes(t *testing.T) {
	nodes := []Node{
		{
			Metadata: struct {
				Name string `json:"name"`
			}{Name: "worker-3"},
			Status: struct {
				Conditions []NodeCondition `json:"conditions"`
			}{Conditions: []NodeCondition{{Type: ConditionReady, Status: ConditionTrue}}},
		},
		{
			Metadata: struct {
				Name string `json:"name"`
			}{Name: "worker-2"},
			Status: struct {
				Conditions []NodeCondition `json:"conditions"`
			}{Conditions: []NodeCondition{{Type: ConditionReady, Status: "False"}}},
		},
		{
			Metadata: struct {
				Name string `json:"name"`
			}{Name: "worker-1"},
			Status: struct {
				Conditions []NodeCondition `json:"conditions"`
			}{Conditions: []NodeCondition{{Type: ConditionReady, Status: ConditionTrue}}},
		},
		{
			Metadata: struct {
				Name string `json:"name"`
			}{Name: "worker-4"},
			Status: struct {
				Conditions []NodeCondition `json:"conditions"`
			}{Conditions: []NodeCondition{{Type: ConditionReady, Status: ConditionTrue}}},
		},
		{
			Metadata: struct {
				Name string `json:"name"`
			}{Name: "worker-5"},
			Spec: struct {
				Unschedulable bool `json:"unschedulable"`
			}{Unschedulable: true},
			Status: struct {
				Conditions []NodeCondition `json:"conditions"`
			}{Conditions: []NodeCondition{{Type: ConditionReady, Status: ConditionTrue}}},
		},
	}

	tests := []struct {
		name    string
		nodes   []Node
		want    []string
		wantErr bool
	}{
		{name: "filters not-ready and unschedulable and sorts by name", nodes: nodes, want: []string{"worker-1", "worker-3", "worker-4"}},
		{name: "single ready node", nodes: nodes[2:3], want: []string{"worker-1"}},
		{name: "no ready nodes errors", nodes: nodes[1:2], wantErr: true},
		{name: "only unschedulable nodes errors", nodes: nodes[4:5], wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectReadyNodes(tc.nodes, "d7y.io/nydus-snapshotter=true")
			if tc.wantErr {
				if err == nil {
					t.Fatalf("selectReadyNodes() = %v, want error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("selectReadyNodes() error = %v", err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("selectReadyNodes() = %v, want %v", got, tc.want)
			}
		})
	}
}
