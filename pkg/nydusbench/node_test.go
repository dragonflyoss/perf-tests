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
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/dragonflyoss/perf-tests/pkg/config"
)

func TestNydusBench_SelectReadyNodes(t *testing.T) {
	makeNode := func(name string, ready bool) node {
		var n node
		n.Metadata.Name = name
		status := "False"
		if ready {
			status = conditionStatusTrue
		}
		n.Status.Conditions = []struct {
			Type   string `json:"type"`
			Status string `json:"status"`
		}{{Type: conditionTypeReady, Status: status}}
		return n
	}

	all := []node{makeNode("worker-3", true), makeNode("worker-2", false), makeNode("worker-1", true), makeNode("worker-4", true)}

	tests := []struct {
		name    string
		nodes   []node
		want    []string
		wantErr bool
	}{
		{name: "filters not-ready and sorts by name", nodes: all, want: []string{"worker-1", "worker-3", "worker-4"}},
		{name: "single ready node", nodes: []node{makeNode("worker-1", true)}, want: []string{"worker-1"}},
		{name: "no ready nodes errors", nodes: []node{makeNode("worker-2", false)}, wantErr: true},
	}

	bench := &nydusBench{config: &config.NydusBenchConfig{NodeSelector: "d7y.io/nydus-snapshotter=true"}}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := bench.selectReadyNodes(tc.nodes)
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

func TestNodeAgent_ParseConfigDigest(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "valid uppercase sha256", raw: `{"status":{"id":"sha256:ABCDEF0123"}}`, want: "sha256:abcdef0123"},
		{name: "non-sha256 ignored", raw: `{"status":{"id":"other"}}`, want: ""},
		{name: "invalid json ignored", raw: `{bad`, want: ""},
	}

	agent := &nodeAgent{}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := agent.parseConfigDigest([]byte(tc.raw)); got != tc.want {
				t.Errorf("parseConfigDigest() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNodeAgent_BuildPod(t *testing.T) {
	tests := []struct {
		name       string
		enableOTel bool
		otelPort   uint32
		wantOTel   bool
	}{
		{name: "starts otel collector when enabled", enableOTel: true, otelPort: 4318, wantOTel: true},
		{name: "skips otel collector when disabled", enableOTel: false, otelPort: 4318, wantOTel: false},
		{name: "skips otel collector when port is zero", enableOTel: true, otelPort: 0, wantOTel: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agent := &nodeAgent{
				config: &config.NydusBenchConfig{
					Namespace:          "nydus-bench",
					ContainerdSocket:   "/run/containerd/containerd.sock",
					CacheDir:           "/var/lib/nydus-snapshotter/cache",
					AgentImage:         "dragonflyoss/nydus-bench:latest",
					ContainerdOTelPort: tc.otelPort,
				},
				nodeName: "worker-1",
				pod:      "nydus-bench-agent-abc-0",
				runID:    "abc",
			}

			data, err := json.Marshal(agent.buildPod(tc.enableOTel))
			if err != nil {
				t.Fatalf("marshal pod: %v", err)
			}

			var p struct {
				Metadata struct {
					Name   string            `json:"name"`
					Labels map[string]string `json:"labels"`
				} `json:"metadata"`
				Spec struct {
					NodeName    string `json:"nodeName"`
					HostNetwork bool   `json:"hostNetwork"`
					Containers  []struct {
						Image   string   `json:"image"`
						Command []string `json:"command"`
						Env     []struct {
							Name  string `json:"name"`
							Value string `json:"value"`
						} `json:"env"`
						VolumeMounts []struct {
							MountPath string `json:"mountPath"`
						} `json:"volumeMounts"`
					} `json:"containers"`
				} `json:"spec"`
			}
			if err := json.Unmarshal(data, &p); err != nil {
				t.Fatalf("unmarshal pod: %v", err)
			}

			if p.Metadata.Labels["component"] != agentComponent || p.Spec.NodeName != "worker-1" || !p.Spec.HostNetwork {
				t.Fatalf("unexpected pod header: %s", data)
			}
			if len(p.Spec.Containers) != 1 || p.Spec.Containers[0].Image != "dragonflyoss/nydus-bench:latest" {
				t.Fatalf("unexpected containers: %s", data)
			}
			cmd := strings.Join(p.Spec.Containers[0].Command, " ")
			if got := strings.Contains(cmd, "containerd-otel-collector"); got != tc.wantOTel {
				t.Errorf("command %q contains otel collector = %v, want %v", cmd, got, tc.wantOTel)
			}
			if len(p.Spec.Containers[0].VolumeMounts) != 2 {
				t.Errorf("len(volumeMounts) = %d, want 2", len(p.Spec.Containers[0].VolumeMounts))
			}
		})
	}
}
