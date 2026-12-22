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
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dragonflyoss/perf-tests/pkg/config"
)

func TestNydusBench_LoadWorkloads(t *testing.T) {
	dir := t.TempDir()

	singleFile := filepath.Join(dir, "single.yaml")
	if err := os.WriteFile(singleFile, []byte(`
defaults:
  readinessProbe:
    httpGet:
      path: /
      port: 80
    initialDelaySeconds: 0
    periodSeconds: 1
workloads:
  - name: nginx
    image: registry.example.com/bench/nginx:1.27-nydus-v3
    replicas: 3
`), 0o600); err != nil {
		t.Fatal(err)
	}

	mixedFile := filepath.Join(dir, "mixed.yaml")
	if err := os.WriteFile(mixedFile, []byte(`
defaults:
  labels:
    suite: nydus-v3
  imagePullSecrets:
    - default-secret
workloads:
  - name: nginx
    image: registry.example.com/bench/nginx:1.27-nydus-v3
  - name: python
    image: registry.example.com/bench/python:3.12-nydus-v3
    replicas: 2
    labels:
      lang: python
    readinessProbe:
      httpGet:
        path: /health
        port: 8080
      initialDelaySeconds: 0
      periodSeconds: 1
`), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		mutate     func(*config.NydusBenchConfig)
		wantCount  int
		wantImages int
		wantErr    bool
		check      func(*testing.T, Workloads)
	}{
		{
			name: "single workload with replicas and pod labels",
			mutate: func(c *config.NydusBenchConfig) {
				c.WorkloadPath = singleFile
				c.PodLabels = []string{"env=perf", "tier=nydus"}
				c.ImagePullSecrets = []string{"regcred"}
			},
			wantCount:  3,
			wantImages: 1,
			check: func(t *testing.T, ws Workloads) {
				if ws[0].Labels["env"] != "perf" || ws[0].Labels["tier"] != "nydus" {
					t.Errorf("labels = %v, want env=perf tier=nydus", ws[0].Labels)
				}
				if ws[0].ReadinessProbe == nil || ws[0].ReadinessProbe.InitialDelaySeconds != 0 || ws[0].ReadinessProbe.PeriodSeconds != 1 {
					t.Errorf("readinessProbe = %+v, want initialDelay=0 period=1", ws[0].ReadinessProbe)
				}
			},
		},
		{
			name: "mixed workloads with defaults",
			mutate: func(c *config.NydusBenchConfig) {
				c.WorkloadPath = mixedFile
				c.PodLabels = []string{"custom=yes"}
			},
			wantCount:  3,
			wantImages: 2,
			check: func(t *testing.T, ws Workloads) {
				if ws[0].Labels["suite"] != "nydus-v3" || ws[0].Labels["custom"] != "yes" {
					t.Errorf("ws[0].Labels = %v", ws[0].Labels)
				}
				if ws[1].Labels["lang"] != "python" || ws[1].ReadinessProbe.HTTPGet.Port != 8080 {
					t.Errorf("ws[1] = %+v", ws[1])
				}
			},
		},
		{
			name: "cli replicas overrides per-workload replicas",
			mutate: func(c *config.NydusBenchConfig) {
				c.WorkloadPath = mixedFile
				c.Replicas = 4
			},
			wantCount:  8,
			wantImages: 2,
		},
		{
			name:    "missing workload file path",
			mutate:  func(c *config.NydusBenchConfig) {},
			wantErr: true,
		},
		{
			name: "invalid pod label",
			mutate: func(c *config.NydusBenchConfig) {
				c.WorkloadPath = singleFile
				c.PodLabels = []string{"broken-label"}
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.New().NydusBench
			tc.mutate(&cfg)

			bench := &nydusBench{config: &cfg}
			got, err := bench.loadWorkloads()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("loadWorkloads() = %v, want error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("loadWorkloads() error = %v", err)
			}
			if len(got) != tc.wantCount {
				t.Fatalf("len(workloads) = %d, want %d", len(got), tc.wantCount)
			}
			if imgs := got.Images(); len(imgs) != tc.wantImages {
				t.Fatalf("len(Images) = %d, want %d", len(imgs), tc.wantImages)
			}
			if tc.check != nil {
				tc.check(t, got)
			}
		})
	}
}

func TestWorkloads_Schedule(t *testing.T) {
	tests := []struct {
		name          string
		workloadCount int
		nodes         []string
		wantMin       int
		wantMax       int
	}{
		{name: "single node gets all workloads", workloadCount: 5, nodes: []string{"worker-1"}, wantMin: 5, wantMax: 5},
		{name: "even spread across 3 nodes", workloadCount: 9, nodes: []string{"w1", "w2", "w3"}, wantMin: 3, wantMax: 3},
		{name: "uneven count balanced within 1", workloadCount: 10, nodes: []string{"w1", "w2", "w3"}, wantMin: 3, wantMax: 4},
		{name: "fewer workloads than nodes", workloadCount: 2, nodes: []string{"w1", "w2", "w3"}, wantMin: 0, wantMax: 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ws := make(Workloads, tc.workloadCount)
			for i := range ws {
				ws[i] = Workload{Image: "img-" + string(rune('a'+i))}
			}

			bindings := ws.Schedule(tc.nodes)
			if len(bindings) != tc.workloadCount {
				t.Fatalf("len(bindings) = %d, want %d", len(bindings), tc.workloadCount)
			}

			counts := make(map[string]int, len(tc.nodes))
			for _, binding := range bindings {
				if !slices.Contains(tc.nodes, binding.nodeName) {
					t.Fatalf("bound to unknown node %q", binding.nodeName)
				}
				counts[binding.nodeName]++
			}
			for _, n := range tc.nodes {
				if counts[n] < tc.wantMin || counts[n] > tc.wantMax {
					t.Errorf("node %s got %d pods, want [%d, %d]", n, counts[n], tc.wantMin, tc.wantMax)
				}
			}
		})
	}
}

func TestPodBindings_ImagesByNode(t *testing.T) {
	bindings := PodBindings{
		{nodeName: "worker-1", workload: Workload{Image: "nginx:v3"}},
		{nodeName: "worker-1", workload: Workload{Image: "nginx:v3"}},
		{nodeName: "worker-1", workload: Workload{Image: "httpd:v3"}},
		{nodeName: "worker-2", workload: Workload{Image: "python:v3"}},
	}

	got := bindings.ImagesByNode()
	if !slices.Equal(got["worker-1"], []string{"nginx:v3", "httpd:v3"}) {
		t.Errorf("worker-1 images = %v, want [nginx:v3 httpd:v3]", got["worker-1"])
	}
	if !slices.Equal(got["worker-2"], []string{"python:v3"}) {
		t.Errorf("worker-2 images = %v, want [python:v3]", got["worker-2"])
	}
}

func TestWorkload_BuildPod(t *testing.T) {
	tests := []struct {
		name     string
		workload Workload
		hostPort int32
		check    func(*testing.T, []byte)
	}{
		{
			name: "preserves custom labels while enforcing internal tracking labels",
			workload: Workload{
				Image: "registry.example.com/bench/nginx:1.27-nydus-v3",
				Labels: map[string]string{
					"team":      "infra",
					"component": "should-not-override",
				},
				ImagePullSecrets: []string{"regcred"},
			},
			check: func(t *testing.T, data []byte) {
				var p struct {
					Metadata struct {
						Labels map[string]string `json:"labels"`
					} `json:"metadata"`
					Spec struct {
						NodeSelector     map[string]string `json:"nodeSelector"`
						ImagePullSecrets []struct {
							Name string `json:"name"`
						} `json:"imagePullSecrets"`
					} `json:"spec"`
				}
				if err := json.Unmarshal(data, &p); err != nil {
					t.Fatalf("unmarshal: %v", err)
				}
				if p.Metadata.Labels["team"] != "infra" || p.Metadata.Labels["component"] != podComponent || p.Metadata.Labels[runLabel] != "abc" {
					t.Errorf("labels = %v", p.Metadata.Labels)
				}
				if p.Spec.NodeSelector["kubernetes.io/hostname"] != "worker-1" || len(p.Spec.ImagePullSecrets) != 1 || p.Spec.ImagePullSecrets[0].Name != "regcred" {
					t.Errorf("spec = %+v", p.Spec)
				}
			},
		},
		{
			name: "renders command args ports and readiness probe",
			workload: Workload{
				Image:   "registry.example.com/bench/python:3.12-nydus-v3",
				Command: []string{"python3"},
				Args:    []string{"-m", "http.server", "8080"},
				Ports:   []ContainerPort{{Name: "http", ContainerPort: 8080}},
				ReadinessProbe: &Probe{
					HTTPGet:             &HTTPGetAction{Path: "/health", Port: 8080},
					InitialDelaySeconds: 1,
					PeriodSeconds:       2,
					TimeoutSeconds:      3,
					FailureThreshold:    5,
				},
			},
			check: func(t *testing.T, data []byte) {
				var p struct {
					Spec struct {
						Containers []struct {
							Command        []string        `json:"command"`
							Args           []string        `json:"args"`
							Ports          []ContainerPort `json:"ports"`
							ReadinessProbe *Probe          `json:"readinessProbe"`
						} `json:"containers"`
					} `json:"spec"`
				}
				if err := json.Unmarshal(data, &p); err != nil {
					t.Fatalf("unmarshal: %v", err)
				}
				c := p.Spec.Containers[0]
				if !slices.Equal(c.Command, []string{"python3"}) || !slices.Equal(c.Args, []string{"-m", "http.server", "8080"}) {
					t.Errorf("command/args = %v %v", c.Command, c.Args)
				}
				if len(c.Ports) != 1 || c.Ports[0].ContainerPort != 8080 || c.ReadinessProbe == nil || c.ReadinessProbe.HTTPGet.Path != "/health" || c.ReadinessProbe.FailureThreshold != 5 {
					t.Errorf("ports/probe = %+v %+v", c.Ports, c.ReadinessProbe)
				}
			},
		},
		{
			name: "enables hostNetwork and rewrites ports with BENCH_PORT",
			workload: Workload{
				Image:       "registry.example.com/bench/nginx:1.27-nydus-v3",
				HostNetwork: true,
				Ports:       []ContainerPort{{Name: "http", ContainerPort: 80}},
				ReadinessProbe: &Probe{
					HTTPGet:       &HTTPGetAction{Path: "/", Port: 80},
					PeriodSeconds: 1,
				},
			},
			hostPort: 20005,
			check: func(t *testing.T, data []byte) {
				var p struct {
					Spec struct {
						HostNetwork bool `json:"hostNetwork"`
						Containers  []struct {
							Env []struct {
								Name  string `json:"name"`
								Value string `json:"value"`
							} `json:"env"`
							Ports          []ContainerPort `json:"ports"`
							ReadinessProbe *Probe          `json:"readinessProbe"`
						} `json:"containers"`
					} `json:"spec"`
				}
				if err := json.Unmarshal(data, &p); err != nil {
					t.Fatalf("unmarshal: %v", err)
				}
				if !p.Spec.HostNetwork {
					t.Errorf("hostNetwork = false, want true")
				}
				c := p.Spec.Containers[0]
				if len(c.Env) != 1 || c.Env[0].Name != "BENCH_PORT" || c.Env[0].Value != "20005" {
					t.Errorf("env = %+v", c.Env)
				}
				if len(c.Ports) != 1 || c.Ports[0].ContainerPort != 20005 || c.ReadinessProbe.HTTPGet.Port != 20005 {
					t.Errorf("ports/probe = %+v %+v", c.Ports, c.ReadinessProbe)
				}
			},
		},
		{
			name: "renders exec readiness probe",
			workload: Workload{
				Image:       "registry.example.com/swebench/task:nydus-v3",
				HostNetwork: true,
				Command:     []string{"/bin/bash", "-c"},
				Args:        []string{"touch /tmp/.bench-ready; exec sleep infinity"},
				ReadinessProbe: &Probe{
					Exec:             &ExecAction{Command: []string{"test", "-f", "/tmp/.bench-ready"}},
					PeriodSeconds:    1,
					TimeoutSeconds:   2,
					FailureThreshold: 120,
				},
			},
			hostPort: 20000,
			check: func(t *testing.T, data []byte) {
				var p struct {
					Spec struct {
						Containers []struct {
							ReadinessProbe *Probe `json:"readinessProbe"`
						} `json:"containers"`
					} `json:"spec"`
				}
				if err := json.Unmarshal(data, &p); err != nil {
					t.Fatalf("unmarshal: %v", err)
				}
				probe := p.Spec.Containers[0].ReadinessProbe
				if probe == nil || probe.Exec == nil || !slices.Equal(probe.Exec.Command, []string{"test", "-f", "/tmp/.bench-ready"}) || probe.FailureThreshold != 120 {
					t.Errorf("readinessProbe = %+v", probe)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.workload.buildPod("nydus-bench", "nydus-bench-abc-0", "abc", "worker-1", tc.hostPort))
			if err != nil {
				t.Fatalf("marshal pod: %v", err)
			}
			tc.check(t, data)
		})
	}
}
