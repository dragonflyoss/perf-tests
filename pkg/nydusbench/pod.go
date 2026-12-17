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
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dragonflyoss/perf-tests/pkg/util"
	"github.com/sirupsen/logrus"
)

const (
	// podPollInterval is the fallback polling interval when pod watch events are delayed or disconnected.
	podPollInterval = 2 * time.Second

	// conditionTypePodScheduled is the Kubernetes PodScheduled condition type.
	conditionTypePodScheduled = "PodScheduled"

	// conditionTypePodReadyToStartContainers is the Kubernetes PodReadyToStartContainers condition type.
	conditionTypePodReadyToStartContainers = "PodReadyToStartContainers"
)

var (
	// pulledDurationRe captures both pull duration and optional waiting-inclusive duration from kubelet Pulled events.
	pulledDurationRe = regexp.MustCompile(`^Successfully pulled image "[^"]*" in (\S+)(?: \((\S+) including waiting\))?`)

	// alreadyPresentRe matches kubelet Pulled events when the image was already cached on the node.
	alreadyPresentRe = regexp.MustCompile(`already present on machine`)

	// containerFailureReasons are waiting reasons that mark a pod startup failed.
	containerFailureReasons = map[string]bool{
		"ErrImagePull":               true,
		"ImagePullBackOff":           true,
		"InvalidImageName":           true,
		"ErrImageNeverPull":          true,
		"CreateContainerConfigError": true,
		"CreateContainerError":       true,
		"CrashLoopBackOff":           true,
		"RunContainerError":          true,
	}
)

// PodSample records the startup lifecycle timings and outcome of a single Pod.
type PodSample struct {
	// Name is the Kubernetes Pod name.
	Name string

	// UID is the Kubernetes Pod UID used to join kubelet events.
	UID string

	// Node is the target node name the Pod was pinned to.
	Node string

	// Image is the container image reference.
	Image string

	// CreatedAt is the local timestamp when this Pod was first observed via watch (or batch create fallback).
	CreatedAt time.Time

	// HasSchedule is true when kube-scheduler bound the Pod (PodScheduled=True).
	HasSchedule bool

	// ScheduleCost is the elapsed time from pod creation to PodScheduled=True.
	ScheduleCost time.Duration

	// HasPodSetup is true when kubelet finished setting up the pod sandbox, network and volumes (PodReadyToStartContainers=True).
	HasPodSetup bool

	// PodSetupCost is the elapsed time from PodScheduled to PodReadyToStartContainers.
	PodSetupCost time.Duration

	// AlreadyPresent is true when kubelet reported the image was already cached on the node.
	AlreadyPresent bool

	// HasPull is true when a kubelet Pulled event was parsed for this Pod.
	HasPull bool

	// PullCost is the kubelet image pull duration excluding queue waiting.
	PullCost time.Duration

	// PullWaitCost is the kubelet image pull queue wait duration (including waiting minus pull).
	PullWaitCost time.Duration

	// HasStart is true when the container reached the Running state.
	HasStart bool

	// StartCost is the elapsed time from pod creation to container Running.
	StartCost time.Duration

	// ContainerStartCost is the elapsed time from sandbox and image ready to container Running.
	ContainerStartCost time.Duration

	// ReadinessCost is the elapsed time from container Running to PodReady=True.
	ReadinessCost time.Duration

	// ReadyCost is the elapsed time from pod creation to PodReady=True.
	ReadyCost time.Duration

	// Err records why the Pod failed to become ready, nil on success.
	Err error
}

// update updates s from a Pod snapshot observed at recvTime and reports whether the pod reached a terminal state.
func (s *PodSample) update(p util.Pod, createStart, recvTime time.Time) bool {
	if p.Metadata.UID != "" {
		s.UID = p.Metadata.UID
	}

	s.anchorCreatedAt(p, createStart, recvTime)

	if !s.HasSchedule && s.isPodScheduled(p) {
		s.HasSchedule = true
		s.ScheduleCost = max(recvTime.Sub(s.CreatedAt), 0)
	}

	if !s.HasPodSetup && s.isPodReadyToStartContainers(p) {
		s.HasPodSetup = true
		s.PodSetupCost = max(recvTime.Sub(s.CreatedAt)-s.ScheduleCost, 0)
	}

	if !s.HasStart && s.isContainerRunning(p) {
		s.HasStart = true
		s.StartCost = max(recvTime.Sub(s.CreatedAt), 0)
		s.ContainerStartCost = max(s.StartCost-s.ScheduleCost-s.PodSetupCost, 0)
	}

	if s.isPodReady(p) {
		if !s.HasStart {
			s.HasStart = true
			s.StartCost = max(recvTime.Sub(s.CreatedAt), 0)
			s.ContainerStartCost = max(s.StartCost-s.ScheduleCost-s.PodSetupCost, 0)
		}
		s.ReadyCost = max(recvTime.Sub(s.CreatedAt), 0)
		s.ReadinessCost = max(s.ReadyCost-s.StartCost, 0)
		logrus.Debugf("pod %s ready on %s in %s", s.Name, s.Node, s.ReadyCost.Round(time.Millisecond))
		return true
	}

	if err := s.podFailure(p); err != nil {
		s.Err = err
		logrus.Errorf("pod %s failed on %s: %v", s.Name, s.Node, err)
		return true
	}

	return false
}

// applyEvents extracts pull and queue wait durations from kubelet Pulled events and derives container run duration.
func (s *PodSample) applyEvents(events []util.Event) {
	for _, e := range events {
		if e.Reason != "Pulled" {
			continue
		}

		if m := pulledDurationRe.FindStringSubmatch(e.Message); m != nil {
			if cost, err := time.ParseDuration(strings.TrimRight(m[1], ".,")); err == nil {
				s.HasPull = true
				s.PullCost = cost
			}
			if m[2] != "" {
				if totalWait, err := time.ParseDuration(strings.TrimRight(m[2], ".,")); err == nil {
					s.PullWaitCost = max(totalWait-s.PullCost, 0)
				}
			}
			break
		}

		if alreadyPresentRe.MatchString(e.Message) {
			s.HasPull = true
			s.AlreadyPresent = true
			s.PullCost = 0
			s.PullWaitCost = 0
			break
		}
	}

	if s.HasStart {
		s.ContainerStartCost = max(s.StartCost-s.ScheduleCost-s.PodSetupCost-s.PullWaitCost-s.PullCost, 0)
	}
}

// anchorCreatedAt records s.CreatedAt from the first observed watch event before any
// lifecycle transition, falling back to createStart when p already progressed.
func (s *PodSample) anchorCreatedAt(p util.Pod, createStart, recvTime time.Time) {
	if !s.CreatedAt.IsZero() {
		return
	}

	if s.isPodScheduled(p) || s.isPodReadyToStartContainers(p) || s.isContainerRunning(p) || s.isPodReady(p) {
		s.CreatedAt = createStart
		return
	}

	s.CreatedAt = recvTime
}

// isPodScheduled reports whether p has condition PodScheduled=True.
func (s *PodSample) isPodScheduled(p util.Pod) bool {
	for _, c := range p.Status.Conditions {
		if c.Type == conditionTypePodScheduled && c.Status == util.ConditionTrue {
			return true
		}
	}

	return false
}

// isPodReadyToStartContainers reports whether p has condition PodReadyToStartContainers=True.
func (s *PodSample) isPodReadyToStartContainers(p util.Pod) bool {
	for _, c := range p.Status.Conditions {
		if c.Type == conditionTypePodReadyToStartContainers && c.Status == util.ConditionTrue {
			return true
		}
	}

	return false
}

// isContainerRunning reports whether any container in p is in the Running state.
func (s *PodSample) isContainerRunning(p util.Pod) bool {
	for _, cs := range p.Status.ContainerStatuses {
		if cs.State.Running != nil {
			return true
		}
	}

	return false
}

// isPodReady reports whether p has condition Ready=True.
func (s *PodSample) isPodReady(p util.Pod) bool {
	for _, c := range p.Status.Conditions {
		if c.Type == util.ConditionReady && c.Status == util.ConditionTrue {
			return true
		}
	}

	return false
}

// podFailure returns a non-nil error when p failed or entered a fatal container waiting or exit state.
func (s *PodSample) podFailure(p util.Pod) error {
	if p.Status.Phase == util.PodFailed {
		if p.Status.Reason != "" {
			return fmt.Errorf("%s: %s", p.Status.Reason, p.Status.Message)
		}

		for _, cs := range p.Status.ContainerStatuses {
			if t := cs.State.Terminated; t != nil {
				return fmt.Errorf("container terminated (%s, exit=%d): %s", t.Reason, t.ExitCode, t.Message)
			}
		}

		return errors.New("pod phase Failed")
	}

	for _, cs := range p.Status.ContainerStatuses {
		if w := cs.State.Waiting; w != nil && containerFailureReasons[w.Reason] {
			return fmt.Errorf("%s: %s", w.Reason, w.Message)
		}
		if t := cs.State.Terminated; t != nil && t.ExitCode != 0 {
			return fmt.Errorf("container exited (%s, exit=%d): %s", t.Reason, t.ExitCode, t.Message)
		}
	}

	return nil
}

// PodSamples is the slice of PodSamples collected across all benchmark pods.
type PodSamples []*PodSample

// Succeeded returns the number of pods that became ready without error.
func (ps PodSamples) Succeeded() int {
	var n int
	for _, s := range ps {
		if s.Err == nil {
			n++
		}
	}

	return n
}

// AlreadyPresentCount returns the number of pods whose image was already cached on the node.
func (ps PodSamples) AlreadyPresentCount() int {
	var n int
	for _, s := range ps {
		if s.Err == nil && s.AlreadyPresent {
			n++
		}
	}

	return n
}

// Passed reports whether the pod failure rate is below util.FailedRateThreshold.
func (ps PodSamples) Passed() bool {
	if len(ps) == 0 {
		return false
	}

	return float64(len(ps)-ps.Succeeded())/float64(len(ps)) < util.FailedRateThreshold
}

// sortedDurations extracts and sorts durations from succeeded pods where pick reports ok=true.
func (ps PodSamples) sortedDurations(pick func(*PodSample) (time.Duration, bool)) []time.Duration {
	costs := make([]time.Duration, 0, len(ps))
	for _, s := range ps {
		if s.Err != nil {
			continue
		}

		if d, ok := pick(s); ok {
			costs = append(costs, d)
		}
	}
	slices.Sort(costs)

	return costs
}

// ScheduleCosts returns sorted pod creation to PodScheduled durations.
func (ps PodSamples) ScheduleCosts() []time.Duration {
	return ps.sortedDurations(func(s *PodSample) (time.Duration, bool) {
		return s.ScheduleCost, s.HasSchedule
	})
}

// PodSetupCosts returns sorted PodScheduled to PodReadyToStartContainers durations.
func (ps PodSamples) PodSetupCosts() []time.Duration {
	return ps.sortedDurations(func(s *PodSample) (time.Duration, bool) {
		return s.PodSetupCost, s.HasPodSetup
	})
}

// PullCosts returns sorted image pull durations of cold-pulled pods.
func (ps PodSamples) PullCosts() []time.Duration {
	return ps.sortedDurations(func(s *PodSample) (time.Duration, bool) {
		return s.PullCost, s.HasPull && !s.AlreadyPresent
	})
}

// PullWaitCosts returns sorted kubelet image pull queue wait durations of cold-pulled pods.
func (ps PodSamples) PullWaitCosts() []time.Duration {
	return ps.sortedDurations(func(s *PodSample) (time.Duration, bool) {
		return s.PullWaitCost, s.HasPull && !s.AlreadyPresent
	})
}

// ContainerStartCosts returns sorted durations from sandbox and image ready to container running.
func (ps PodSamples) ContainerStartCosts() []time.Duration {
	return ps.sortedDurations(func(s *PodSample) (time.Duration, bool) {
		return s.ContainerStartCost, s.HasStart
	})
}

// ReadinessCosts returns sorted durations from container running to PodReady.
func (ps PodSamples) ReadinessCosts() []time.Duration {
	return ps.sortedDurations(func(s *PodSample) (time.Duration, bool) {
		return s.ReadinessCost, s.HasStart
	})
}

// StartCosts returns sorted pod creation to container running durations.
func (ps PodSamples) StartCosts() []time.Duration {
	return ps.sortedDurations(func(s *PodSample) (time.Duration, bool) {
		return s.StartCost, s.HasStart
	})
}

// ReadyCosts returns sorted pod creation to PodReady durations.
func (ps PodSamples) ReadyCosts() []time.Duration {
	return ps.sortedDurations(func(s *PodSample) (time.Duration, bool) {
		return s.ReadyCost, true
	})
}

// runPods starts a pod watch, creates all bound pods concurrently,
// records sub-second start/ready timestamps from the watch stream, and enriches pull
// timings from kubelet Pulled events.
func (b *nydusBench) runPods(ctx context.Context, runID string, bindings PodBindings) (PodSamples, error) {
	label := runLabel + "=" + runID

	samples := make(PodSamples, 0, len(bindings))
	pending := make(map[string]*PodSample, len(bindings))
	manifests := make([]any, 0, len(bindings))
	nodePorts := make(map[string]int32)
	for i := range bindings {
		binding := &bindings[i]
		name := fmt.Sprintf("nydus-bench-%s-%d", runID, i)
		sample := &PodSample{Name: name, Node: binding.nodeName, Image: binding.workload.Image}
		samples = append(samples, sample)
		pending[name] = sample

		var hostPort int32
		if binding.workload.HostNetwork {
			hostPort = hostNetworkBasePort + nodePorts[binding.nodeName]
			nodePorts[binding.nodeName] += int32(max(len(binding.workload.Ports), 1))
		}
		manifests = append(manifests, binding.workload.buildPod(b.config.Namespace, name, runID, binding.nodeName, hostPort))
	}

	watchCtx, cancelWatch := context.WithCancel(ctx)
	eventCh, errCh := util.WatchPods(watchCtx, b.config.Namespace, label)

	createStart := time.Now()
	createErrCh := make(chan error, 1)
	var createWg sync.WaitGroup
	createWg.Go(func() {
		createErrCh <- util.NewPodCreator().Create(watchCtx, manifests)
	})
	defer func() {
		cancelWatch()
		createWg.Wait()
	}()

	// Poll fallback catches any state transitions missed if the watch stream reconnects.
	pollTicker := time.NewTicker(podPollInterval)
	defer pollTicker.Stop()

	for len(pending) > 0 {
		select {
		case <-ctx.Done():
			for _, s := range pending {
				s.Err = fmt.Errorf("timed out waiting for pod ready: %w", ctx.Err())
			}

			return samples, nil
		case err := <-createErrCh:
			createErrCh = nil
			if err != nil {
				return nil, err
			}
		case ev, ok := <-eventCh:
			if !ok {
				// Watch exited unexpectedly; rely on periodic list fallback.
				eventCh = nil
				continue
			}

			if s, exists := pending[ev.Pod.Metadata.Name]; exists && s.update(ev.Pod, createStart, ev.RecvTime) {
				delete(pending, ev.Pod.Metadata.Name)
			}
		case err, ok := <-errCh:
			if ok && err != nil && ctx.Err() == nil {
				logrus.Debugf("pod watch ended, continuing with polling: %v", err)
			}
			errCh = nil
		case <-pollTicker.C:
			pods, err := util.ListPods(ctx, b.config.Namespace, label)
			if err != nil {
				logrus.Debugf("poll pods failed: %v", err)
				continue
			}

			now := time.Now()
			for _, p := range pods {
				if s, exists := pending[p.Metadata.Name]; exists && s.update(p, createStart, now) {
					delete(pending, p.Metadata.Name)
				}
			}
		}
	}

	if createErrCh != nil {
		if err := <-createErrCh; err != nil {
			return nil, err
		}
	}

	// Enrich every pod with sub-second kubelet Pulled event durations.
	events, err := util.ListPodEvents(ctx, b.config.Namespace)
	if err != nil {
		logrus.Warnf("failed to list pod events for pull timings: %v", err)
		return samples, nil
	}

	for _, s := range samples {
		if s.UID == "" {
			continue
		}

		s.applyEvents(events[s.UID])
	}

	return samples, nil
}
