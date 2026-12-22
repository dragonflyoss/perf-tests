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
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// runLabel is the label key of the run id on benchmark pods.
	runLabel = "nydus-bench-run"

	// podComponent is the component label of the benchmark pods.
	podComponent = "nydus-bench-pod"

	// podLabelSelector selects all pods created by the benchmark.
	podLabelSelector = "component=" + podComponent

	// hostNetworkBasePort is the first port assigned per node to hostNetwork benchmark pods.
	hostNetworkBasePort int32 = 20000
)

// WorkloadConfig is the YAML configuration defining workloads for nydus-bench.
type WorkloadConfig struct {
	// Defaults are inherited by every workload entry unless overridden.
	Defaults WorkloadDefaults `yaml:"defaults,omitempty"`

	// Workloads are the container workloads to schedule across target nodes.
	Workloads []Workload `yaml:"workloads"`
}

// WorkloadDefaults holds Pod fields inherited by every workload entry.
type WorkloadDefaults struct {
	// Labels are extra Pod metadata labels.
	Labels map[string]string `yaml:"labels,omitempty"`

	// ImagePullSecrets are Kubernetes secret names for private registries.
	ImagePullSecrets []string `yaml:"imagePullSecrets,omitempty"`

	// HostNetwork runs benchmark pods in the host network namespace when true.
	HostNetwork bool `yaml:"hostNetwork,omitempty"`

	// ReadinessProbe is the default container readiness probe.
	ReadinessProbe *Probe `yaml:"readinessProbe,omitempty"`
}

// Workload defines one container workload entry.
type Workload struct {
	// Name is a short identifier for this workload.
	Name string `yaml:"name,omitempty"`

	// Image is the Nydus v3 image reference.
	Image string `yaml:"image"`

	// Replicas is how many pods of this image to launch (default 1).
	Replicas uint32 `yaml:"replicas,omitempty"`

	// Command overrides the container entrypoint when non-empty.
	Command []string `yaml:"command,omitempty"`

	// Args overrides the container arguments when non-empty.
	Args []string `yaml:"args,omitempty"`

	// Ports are network ports exposed by the container.
	Ports []ContainerPort `yaml:"ports,omitempty"`

	// Labels are extra Pod metadata labels for this workload.
	Labels map[string]string `yaml:"labels,omitempty"`

	// ImagePullSecrets are Kubernetes secret names for this workload.
	ImagePullSecrets []string `yaml:"imagePullSecrets,omitempty"`

	// HostNetwork runs this workload in the host network namespace when true.
	HostNetwork bool `yaml:"hostNetwork,omitempty"`

	// ReadinessProbe overrides the default readiness probe for this workload.
	ReadinessProbe *Probe `yaml:"readinessProbe,omitempty"`
}

// ContainerPort represents a network port in a single container, matching core/v1.ContainerPort.
type ContainerPort struct {
	// Name is the port name.
	Name string `yaml:"name,omitempty"`

	// ContainerPort is the number of the port to expose on the pod's IP address.
	ContainerPort int32 `yaml:"containerPort"`
}

// Probe describes a health check to be performed against a container, matching core/v1.Probe.
type Probe struct {
	// HTTPGet specifies the HTTP request to perform.
	HTTPGet *HTTPGetAction `yaml:"httpGet,omitempty"`

	// Exec specifies the command action to take.
	Exec *ExecAction `yaml:"exec,omitempty"`

	// InitialDelaySeconds is the number of seconds after the container has started before probing.
	InitialDelaySeconds int32 `yaml:"initialDelaySeconds,omitempty"`

	// PeriodSeconds is how often (in seconds) to perform the probe.
	PeriodSeconds int32 `yaml:"periodSeconds,omitempty"`

	// TimeoutSeconds is the number of seconds after which the probe times out.
	TimeoutSeconds int32 `yaml:"timeoutSeconds,omitempty"`

	// FailureThreshold is the minimum consecutive failures for the probe to be considered failed.
	FailureThreshold int32 `yaml:"failureThreshold,omitempty"`
}

// clone returns a deep copy of p.
func (p *Probe) clone() *Probe {
	cp := *p
	if p.HTTPGet != nil {
		httpCopy := *p.HTTPGet
		cp.HTTPGet = &httpCopy
	}
	if p.Exec != nil {
		cp.Exec = &ExecAction{Command: slices.Clone(p.Exec.Command)}
	}

	return &cp
}

// toManifest builds the Kubernetes probe manifest for p, returning nil when no action is configured.
func (p *Probe) toManifest(hostNetwork bool, hostPort int32) map[string]any {
	if p == nil {
		return nil
	}

	probe := map[string]any{
		"initialDelaySeconds": p.InitialDelaySeconds,
	}
	switch {
	case p.HTTPGet != nil:
		probePort := p.HTTPGet.Port
		if hostNetwork && hostPort > 0 {
			probePort = hostPort
		}
		probe["httpGet"] = map[string]any{
			"path": p.HTTPGet.Path,
			"port": probePort,
		}
	case p.Exec != nil && len(p.Exec.Command) > 0:
		probe["exec"] = map[string]any{
			"command": p.Exec.Command,
		}
	default:
		return nil
	}

	if p.PeriodSeconds > 0 {
		probe["periodSeconds"] = p.PeriodSeconds
	}
	if p.TimeoutSeconds > 0 {
		probe["timeoutSeconds"] = p.TimeoutSeconds
	}
	if p.FailureThreshold > 0 {
		probe["failureThreshold"] = p.FailureThreshold
	}

	return probe
}

// HTTPGetAction describes an action based on HTTP Get requests, matching core/v1.HTTPGetAction.
type HTTPGetAction struct {
	// Path is the path to access on the HTTP server.
	Path string `yaml:"path"`

	// Port is the container port number to access.
	Port int32 `yaml:"port"`
}

// ExecAction describes a "run in container" action, matching core/v1.ExecAction.
type ExecAction struct {
	// Command is the command line to execute inside the container.
	Command []string `yaml:"command"`
}

// Workloads is the expanded list of workloads ready to be scheduled onto target nodes.
type Workloads []Workload

// PodBinding binds one workload to a target Kubernetes node name.
type PodBinding struct {
	// workload is the container workload spec for this pod.
	workload Workload

	// nodeName is the spec.nodeName target assigned to this pod.
	nodeName string
}

// PodBindings is the list of workloads bound to target nodes.
type PodBindings []PodBinding

// loadWorkloads reads b.config.WorkloadPath and expands each entry by its replica count.
func (b *nydusBench) loadWorkloads() (Workloads, error) {
	if b.config.WorkloadPath == "" {
		return nil, errors.New("--workload-path is required")
	}

	extraLabels, err := b.parsePodLabels(b.config.PodLabels)
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(b.config.WorkloadPath)
	if err != nil {
		return nil, fmt.Errorf("read workload file %s: %w", b.config.WorkloadPath, err)
	}

	var cfg WorkloadConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse workload file %s: %w", b.config.WorkloadPath, err)
	}
	if len(cfg.Workloads) == 0 {
		return nil, fmt.Errorf("workload file %s contains no workloads", b.config.WorkloadPath)
	}

	expanded := make(Workloads, 0, len(cfg.Workloads))
	for i := range cfg.Workloads {
		entry := &cfg.Workloads[i]
		if strings.TrimSpace(entry.Image) == "" {
			return nil, fmt.Errorf("workload[%d] has an empty image", i)
		}

		replicas := entry.Replicas
		if b.config.Replicas > 0 {
			replicas = b.config.Replicas
		} else if replicas == 0 {
			replicas = 1
		}

		resolved := entry.applyDefaults(cfg.Defaults, extraLabels, b.config.ImagePullSecrets)
		for range replicas {
			expanded = append(expanded, resolved)
		}
	}

	return expanded, nil
}

// parsePodLabels parses key=value pairs from --pod-label flags.
func (b *nydusBench) parsePodLabels(raw []string) (map[string]string, error) {
	parsed := make(map[string]string, len(raw))
	for _, entry := range raw {
		key, val, ok := strings.Cut(entry, "=")
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid pod label %q, expected key=value", entry)
		}

		parsed[key] = val
	}

	return parsed, nil
}

// applyDefaults returns a copy of w with WorkloadDefaults, extra Pod labels and imagePullSecrets applied.
func (w *Workload) applyDefaults(defaults WorkloadDefaults, extraLabels map[string]string, extraPullSecrets []string) Workload {
	out := *w

	labels := make(map[string]string, len(defaults.Labels)+len(out.Labels)+len(extraLabels))
	maps.Copy(labels, defaults.Labels)
	maps.Copy(labels, out.Labels)
	maps.Copy(labels, extraLabels)
	out.Labels = labels

	secrets := make([]string, 0, len(defaults.ImagePullSecrets)+len(out.ImagePullSecrets)+len(extraPullSecrets))
	for _, s := range slices.Concat(defaults.ImagePullSecrets, out.ImagePullSecrets, extraPullSecrets) {
		s = strings.TrimSpace(s)
		if s != "" && !slices.Contains(secrets, s) {
			secrets = append(secrets, s)
		}
	}
	out.ImagePullSecrets = secrets
	out.HostNetwork = out.HostNetwork || defaults.HostNetwork

	if out.ReadinessProbe == nil && defaults.ReadinessProbe != nil {
		out.ReadinessProbe = defaults.ReadinessProbe.clone()
	}

	if len(out.Ports) == 0 && out.ReadinessProbe != nil && out.ReadinessProbe.HTTPGet != nil && out.ReadinessProbe.HTTPGet.Port > 0 {
		out.Ports = []ContainerPort{{Name: "http", ContainerPort: out.ReadinessProbe.HTTPGet.Port}}
	}

	return out
}

// buildPod constructs the Kubernetes Pod manifest for w bound to nodeName.
// When w.HostNetwork is true and hostPort > 0, it injects BENCH_PORT and rewrites
// container and HTTP readiness probe ports so multiple pods on one node do not collide.
func (w *Workload) buildPod(namespace, name, runID, nodeName string, hostPort int32) map[string]any {
	labels := make(map[string]string, len(w.Labels)+3)
	maps.Copy(labels, w.Labels)
	// Internal tracking labels always take precedence so cleanup and watch selectors stay intact.
	labels["app"] = "dragonfly"
	labels["component"] = podComponent
	labels[runLabel] = runID

	container := map[string]any{
		"name":            "app",
		"image":           w.Image,
		"imagePullPolicy": "IfNotPresent",
	}

	if len(w.Command) > 0 {
		container["command"] = w.Command
	}

	if len(w.Args) > 0 {
		container["args"] = w.Args
	}

	if w.HostNetwork && hostPort > 0 {
		container["env"] = []any{map[string]any{"name": "BENCH_PORT", "value": strconv.Itoa(int(hostPort))}}
	}

	if len(w.Ports) > 0 {
		ports := make([]any, 0, len(w.Ports))
		for i, p := range w.Ports {
			port := p.ContainerPort
			if w.HostNetwork && hostPort > 0 {
				port = hostPort + int32(i)
			}

			pm := map[string]any{"containerPort": port}
			if p.Name != "" {
				pm["name"] = p.Name
			}

			ports = append(ports, pm)
		}

		container["ports"] = ports
	}

	if probe := w.ReadinessProbe.toManifest(w.HostNetwork, hostPort); probe != nil {
		container["readinessProbe"] = probe
	}

	spec := map[string]any{
		"nodeSelector":                  map[string]string{"kubernetes.io/hostname": nodeName},
		"restartPolicy":                 "Never",
		"terminationGracePeriodSeconds": 0,
		"tolerations":                   []any{map[string]any{"operator": "Exists"}},
		"containers":                    []any{container},
	}

	if w.HostNetwork {
		spec["hostNetwork"] = true
	}

	if len(w.ImagePullSecrets) > 0 {
		secrets := make([]any, 0, len(w.ImagePullSecrets))
		for _, s := range w.ImagePullSecrets {
			secrets = append(secrets, map[string]any{"name": s})
		}
		spec["imagePullSecrets"] = secrets
	}

	return map[string]any{
		"apiVersion": "v1",
		"kind":       "Pod",
		"metadata": map[string]any{
			"name":      name,
			"namespace": namespace,
			"labels":    labels,
		},
		"spec": spec,
	}
}

// Images returns the deduplicated list of image references in order of appearance.
func (ws Workloads) Images() []string {
	seen := make(map[string]struct{}, len(ws))
	images := make([]string, 0, len(ws))
	for _, w := range ws {
		if _, ok := seen[w.Image]; ok {
			continue
		}

		seen[w.Image] = struct{}{}
		images = append(images, w.Image)
	}

	return images
}

// Schedule randomly binds workloads across nodeNames while keeping per-node counts balanced.
func (ws Workloads) Schedule(nodeNames []string) PodBindings {
	shuffledNodes := make([]string, len(nodeNames))
	copy(shuffledNodes, nodeNames)
	rand.Shuffle(len(shuffledNodes), func(i, j int) {
		shuffledNodes[i], shuffledNodes[j] = shuffledNodes[j], shuffledNodes[i]
	})

	targets := make([]string, len(ws))
	for i := range targets {
		targets[i] = shuffledNodes[i%len(shuffledNodes)]
	}
	rand.Shuffle(len(targets), func(i, j int) {
		targets[i], targets[j] = targets[j], targets[i]
	})

	bindings := make(PodBindings, len(ws))
	for i, w := range ws {
		bindings[i] = PodBinding{workload: w, nodeName: targets[i]}
	}

	return bindings
}

// ImagesByNode returns the deduplicated images bound to each node name.
func (b PodBindings) ImagesByNode() map[string][]string {
	seen := make(map[string]map[string]struct{})
	byNode := make(map[string][]string)
	for _, binding := range b {
		if seen[binding.nodeName] == nil {
			seen[binding.nodeName] = make(map[string]struct{})
		}
		if _, ok := seen[binding.nodeName][binding.workload.Image]; ok {
			continue
		}

		seen[binding.nodeName][binding.workload.Image] = struct{}{}
		byNode[binding.nodeName] = append(byNode[binding.nodeName], binding.workload.Image)
	}

	return byNode
}
