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
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dragonflyoss/perf-tests/pkg/config"
	"github.com/dragonflyoss/perf-tests/pkg/nydus"
	"github.com/dragonflyoss/perf-tests/pkg/util"
	"github.com/sirupsen/logrus"
)

const (
	// agentComponent is the component label of the node agent pods.
	agentComponent = "nydus-bench-agent"

	// podPhaseRunning is the phase of a pod whose containers have started.
	podPhaseRunning = "Running"

	// conditionTypeReady is the Kubernetes Ready condition type for Nodes and Pods.
	conditionTypeReady = "Ready"

	// conditionStatusTrue is the Kubernetes True condition status.
	conditionStatusTrue = "True"
)

// node is the subset of a Kubernetes Node read by node selection.
type node struct {
	// Metadata holds the Kubernetes object name.
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`

	// Status holds the node readiness conditions.
	Status struct {
		Conditions []struct {
			Type   string `json:"type"`
			Status string `json:"status"`
		} `json:"conditions"`
	} `json:"status"`
}

// isReady reports whether the node has condition Ready=True.
func (n *node) isReady() bool {
	for _, c := range n.Status.Conditions {
		if c.Type == conditionTypeReady && c.Status == conditionStatusTrue {
			return true
		}
	}

	return false
}

// resolveNodes returns all sorted Ready nodes matching the configured node selector.
func (b *nydusBench) resolveNodes(ctx context.Context) ([]string, error) {
	args := []string{"get", "nodes", "-o", "json"}
	if b.config.NodeSelector != "" {
		args = append(args, "-l", b.config.NodeSelector)
	}

	output, err := util.KubeCtlCommand(ctx, args...).Output()
	if err != nil {
		return nil, fmt.Errorf("list nodes (selector=%q): %w \nmessage: %s", b.config.NodeSelector, err, util.Stderr(err))
	}

	var list struct {
		Items []node `json:"items"`
	}
	if err := json.Unmarshal(output, &list); err != nil {
		return nil, fmt.Errorf("parse nodes json: %w", err)
	}

	return b.selectReadyNodes(list.Items)
}

// selectReadyNodes filters Ready nodes and sorts them by name.
func (b *nydusBench) selectReadyNodes(nodes []node) ([]string, error) {
	ready := make([]string, 0, len(nodes))
	for i := range nodes {
		if !nodes[i].isReady() {
			logrus.Warnf("node %s is not ready, skipping", nodes[i].Metadata.Name)
			continue
		}

		ready = append(ready, nodes[i].Metadata.Name)
	}
	slices.Sort(ready)

	if len(ready) == 0 {
		return nil, fmt.Errorf("no ready node found for selector %q", b.config.NodeSelector)
	}

	return ready, nil
}

// agentSelector returns the label selector for all node agent pods in runID.
func (b *nydusBench) agentSelector(runID string) string {
	return fmt.Sprintf("component=%s,%s=%s", agentComponent, runLabel, runID)
}

// startNodeAgents launches one privileged agent pod on each node in a single batch and waits until all are running.
func (b *nydusBench) startNodeAgents(ctx context.Context, nodeNames []string, runID string, enableOTel bool) ([]*nodeAgent, error) {
	agents := make([]*nodeAgent, 0, len(nodeNames))
	manifests := make([]any, 0, len(nodeNames))
	for i, nodeName := range nodeNames {
		agent := &nodeAgent{
			config:   b.config,
			nodeName: nodeName,
			pod:      fmt.Sprintf("nydus-bench-agent-%s-%d", runID, i),
			runID:    runID,
		}
		agents = append(agents, agent)
		manifests = append(manifests, agent.buildPod(enableOTel))
	}

	if err := util.CreatePods(ctx, manifests); err != nil {
		return nil, fmt.Errorf("create agent pods on %d nodes: %w", len(nodeNames), err)
	}

	pods, err := util.WaitForPods(ctx, b.config.Namespace, b.agentSelector(runID), len(nodeNames), func(p util.Pod) bool {
		return p.Status.Phase == podPhaseRunning || p.Status.Phase == util.PodFailed
	})
	if err != nil {
		b.stopNodeAgents(context.WithoutCancel(ctx), runID)
		return nil, fmt.Errorf("wait for agent pods: %w", err)
	}

	for _, p := range pods {
		if p.Status.Phase == util.PodFailed {
			logs, err := util.PodLogs(context.WithoutCancel(ctx), b.config.Namespace, p.Metadata.Name)
			if err != nil {
				logs = err.Error()
			}
			b.stopNodeAgents(context.WithoutCancel(ctx), runID)
			return nil, fmt.Errorf("agent pod %s failed on %s: %s", p.Metadata.Name, p.Spec.NodeName, logs)
		}
	}

	if enableOTel && b.config.ContainerdOTelPort > 0 {
		var wg sync.WaitGroup
		for _, agent := range agents {
			wg.Go(func() {
				agent.otelActive = agent.isOTelHealthy(ctx)
				if !agent.otelActive {
					logrus.Warnf("containerd OTLP collector on %s:%d is unavailable (port may be in use); containerd OTel breakdown will be skipped on this node", agent.nodeName, b.config.ContainerdOTelPort)
				}
			})
		}
		wg.Wait()
	}

	return agents, nil
}

// stopNodeAgents deletes all agent pods belonging to runID.
func (b *nydusBench) stopNodeAgents(ctx context.Context, runID string) {
	if err := util.DeletePods(ctx, b.config.Namespace, b.agentSelector(runID)); err != nil {
		logrus.Errorf("failed to delete agent pods: %v", err)
	}
}

// nodeAgent manages a privileged hostNetwork pod on one target node for
// cold-start cleanup, localhost /metrics scraping and containerd OTLP capture.
type nodeAgent struct {
	// config is the benchmark configuration.
	config *config.NydusBenchConfig

	// nodeName is the Kubernetes node name pinned to this agent.
	nodeName string

	// pod is the agent Pod name.
	pod string

	// runID links all agent pods of one benchmark or cleanup invocation.
	runID string

	// otelActive is true when the in-pod containerd OTLP/HTTP collector is healthy.
	otelActive bool
}

// exec executes arg inside the node agent container and returns stdout.
func (a *nodeAgent) exec(ctx context.Context, arg ...string) ([]byte, error) {
	podExec := util.NewPodExec(a.config.Namespace, a.pod, "agent")
	return podExec.Command(ctx, arg...).Output()
}

// isOTelHealthy reports whether the in-pod containerd OTLP collector responds on /healthz.
func (a *nodeAgent) isOTelHealthy(ctx context.Context) bool {
	url := fmt.Sprintf("http://127.0.0.1:%d/healthz", a.config.ContainerdOTelPort)
	_, err := a.exec(ctx, "curl", "-fsS", "--retry", "5", "--retry-connrefused", "--retry-delay", "1", url)
	return err == nil
}

// scrapeMetrics fetches and parses http://127.0.0.1:<port>/metrics from nydus-snapshotter.
func (a *nodeAgent) scrapeMetrics(ctx context.Context) (*nydus.Metrics, error) {
	url := fmt.Sprintf("http://127.0.0.1:%d/metrics", a.config.MetricsPort)
	output, err := a.exec(ctx, "curl", "-fsS", url)
	if err != nil {
		return nil, fmt.Errorf("scrape nydus metrics on %s (%s): %w \nmessage: %s", a.nodeName, url, err, util.Stderr(err))
	}

	metrics := &nydus.Metrics{}
	if err := metrics.Parse(output); err != nil {
		return nil, fmt.Errorf("parse nydus metrics on %s: %w", a.nodeName, err)
	}

	return metrics, nil
}

// waitPrefetch polls /metrics on this node until background prefetch becomes idle or maxWait expires.
func (a *nodeAgent) waitPrefetch(ctx context.Context, initial *nydus.Metrics, maxWait time.Duration) *nydus.Metrics {
	if initial.CacheUncachedBytes == 0 && initial.CacheCachedBytes > 0 {
		return initial
	}

	start := time.Now()
	deadline := start.Add(maxWait)
	last := initial
	lastChange := start

	ticker := time.NewTicker(prefetchPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return last
		case now := <-ticker.C:
			current, err := a.scrapeMetrics(ctx)
			if err != nil {
				logrus.Debugf("prefetch poll scrape failed on %s: %v", a.nodeName, err)
				if now.After(deadline) {
					return last
				}
				continue
			}

			if current.BackendPrefetch.Op.Counts.Total != last.BackendPrefetch.Op.Counts.Total ||
				current.CacheUncachedBytes != last.CacheUncachedBytes {
				lastChange = now
			}
			last = current

			if (current.CacheUncachedBytes == 0 && current.CacheCachedBytes > 0) ||
				now.Sub(lastChange) >= prefetchQuietDuration ||
				now.After(deadline) {
				return last
			}
		}
	}
}

// resetOTel clears any buffered spans before a benchmark run starts.
func (a *nodeAgent) resetOTel(ctx context.Context) {
	if !a.otelActive {
		return
	}

	url := fmt.Sprintf("http://127.0.0.1:%d/reset", a.config.ContainerdOTelPort)
	if _, err := a.exec(ctx, "curl", "-fsS", "-X", "POST", url); err != nil {
		logrus.Warnf("failed to reset OTel spans on %s: %v", a.nodeName, err)
	}
}

// fetchOTelSpans retrieves all containerd resolver spans captured during the run.
func (a *nodeAgent) fetchOTelSpans(ctx context.Context) ([]util.OTelSpan, error) {
	if !a.otelActive {
		return nil, nil
	}

	url := fmt.Sprintf("http://127.0.0.1:%d/spans", a.config.ContainerdOTelPort)
	output, err := a.exec(ctx, "curl", "-fsS", url)
	if err != nil {
		return nil, fmt.Errorf("fetch OTel spans on %s: %w \nmessage: %s", a.nodeName, err, util.Stderr(err))
	}

	var spans []util.OTelSpan
	if err := json.Unmarshal(output, &spans); err != nil {
		return nil, fmt.Errorf("decode OTel spans on %s: %w", a.nodeName, err)
	}

	return spans, nil
}

// inspectImageDigests queries crictl inspecti for each image to obtain exact config digests.
func (a *nodeAgent) inspectImageDigests(ctx context.Context, images []string) util.ImageDigests {
	digests := util.ImageDigests{
		Configs:    make(map[string]struct{}, len(images)),
		Bootstraps: make(map[string]struct{}),
	}

	for _, image := range images {
		output, err := a.exec(ctx, "crictl", "inspecti", "-o", "json", image)
		if err != nil {
			logrus.Debugf("inspecti %s on %s failed: %v", image, a.nodeName, err)
			continue
		}

		if digest := a.parseConfigDigest(output); digest != "" {
			digests.Configs[digest] = struct{}{}
		}
	}

	return digests
}

// parseConfigDigest extracts the lowercase sha256 config digest from crictl inspecti -o json.
func (a *nodeAgent) parseConfigDigest(raw []byte) string {
	var resp struct {
		Status struct {
			ID string `json:"id"`
		} `json:"status"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return ""
	}

	id := strings.ToLower(strings.TrimSpace(resp.Status.ID))
	if strings.HasPrefix(id, "sha256:") {
		return id
	}

	return ""
}

// buildPod constructs the privileged hostNetwork Pod manifest for this node agent.
func (a *nodeAgent) buildPod(enableOTel bool) map[string]any {
	endpoint := "unix://" + a.config.ContainerdSocket

	// Run containerd-otel-collector in the background (best-effort if port is busy) so the agent stays alive.
	cmdScript := "trap 'exit 0' TERM INT; sleep infinity & wait"
	if enableOTel && a.config.ContainerdOTelPort > 0 {
		cmdScript = fmt.Sprintf(
			"trap 'kill 0 2>/dev/null; exit 0' TERM INT; "+
				"dfbench nydus-bench containerd-otel-collector --port %d >/tmp/otel.log 2>&1 & "+
				"sleep infinity & wait",
			a.config.ContainerdOTelPort,
		)
	}

	return map[string]any{
		"apiVersion": "v1",
		"kind":       "Pod",
		"metadata": map[string]any{
			"name":      a.pod,
			"namespace": a.config.Namespace,
			"labels": map[string]string{
				"app":       "dragonfly",
				"component": agentComponent,
				runLabel:    a.runID,
			},
		},
		"spec": map[string]any{
			"nodeName":                      a.nodeName,
			"hostNetwork":                   true,
			"restartPolicy":                 "Never",
			"terminationGracePeriodSeconds": 0,
			"tolerations":                   []any{map[string]any{"operator": "Exists"}},
			"securityContext":               map[string]any{"runAsUser": 0, "runAsGroup": 0},
			"volumes": []any{
				map[string]any{
					"name":     "containerd-socket",
					"hostPath": map[string]any{"path": a.config.ContainerdSocket, "type": "Socket"},
				},
				map[string]any{
					"name":     "nydus-cache",
					"hostPath": map[string]any{"path": a.config.CacheDir, "type": "DirectoryOrCreate"},
				},
			},
			"containers": []any{map[string]any{
				"name":            "agent",
				"image":           a.config.AgentImage,
				"imagePullPolicy": "IfNotPresent",
				"command":         []string{"sh", "-c", cmdScript},
				"env": []any{
					map[string]any{"name": "CONTAINER_RUNTIME_ENDPOINT", "value": endpoint},
					map[string]any{"name": "IMAGE_SERVICE_ENDPOINT", "value": endpoint},
				},
				"securityContext": map[string]any{"privileged": true},
				"volumeMounts": []any{
					map[string]any{"name": "containerd-socket", "mountPath": a.config.ContainerdSocket},
					map[string]any{"name": "nydus-cache", "mountPath": a.config.CacheDir},
				},
			}},
		},
	}
}
