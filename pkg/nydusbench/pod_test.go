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
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/dragonflyoss/perf-tests/pkg/util"
)

func TestPodSample_ApplyEvents(t *testing.T) {
	tests := []struct {
		name               string
		scheduleCost       time.Duration
		podSetupCost       time.Duration
		startCost          time.Duration
		eventMsg           string
		wantPresent        bool
		wantPull           time.Duration
		wantPullWait       time.Duration
		wantContainerStart time.Duration
	}{
		{
			name:               "cold pull with kubelet waiting",
			scheduleCost:       50 * time.Millisecond,
			podSetupCost:       100 * time.Millisecond,
			startCost:          950 * time.Millisecond,
			eventMsg:           `Successfully pulled image "nginx:nydus-v3" in 250ms (550ms including waiting). Image size: 12345 bytes.`,
			wantPull:           250 * time.Millisecond,
			wantPullWait:       300 * time.Millisecond,
			wantContainerStart: 250 * time.Millisecond,
		},
		{
			name:               "cold pull without waiting",
			scheduleCost:       20 * time.Millisecond,
			podSetupCost:       80 * time.Millisecond,
			startCost:          700 * time.Millisecond,
			eventMsg:           `Successfully pulled image "nginx:nydus-v3" in 200ms. Image size: 12345 bytes.`,
			wantPull:           200 * time.Millisecond,
			wantPullWait:       0,
			wantContainerStart: 400 * time.Millisecond,
		},
		{
			name:               "local cache hit already present",
			scheduleCost:       20 * time.Millisecond,
			podSetupCost:       60 * time.Millisecond,
			startCost:          360 * time.Millisecond,
			eventMsg:           `Container image "nginx:nydus-v3" already present on machine`,
			wantPresent:        true,
			wantPull:           0,
			wantPullWait:       0,
			wantContainerStart: 280 * time.Millisecond,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := &PodSample{
				HasSchedule:  true,
				ScheduleCost: tc.scheduleCost,
				HasPodSetup:  true,
				PodSetupCost: tc.podSetupCost,
				HasStart:     true,
				StartCost:    tc.startCost,
			}
			s.applyEvents([]util.Event{{Reason: "Pulled", Message: tc.eventMsg}})

			if s.AlreadyPresent != tc.wantPresent || s.PullCost != tc.wantPull || s.PullWaitCost != tc.wantPullWait || s.ContainerStartCost != tc.wantContainerStart {
				t.Errorf("sample = %+v, want present=%v pull=%v wait=%v containerStart=%v",
					s, tc.wantPresent, tc.wantPull, tc.wantPullWait, tc.wantContainerStart)
			}
		})
	}
}

func TestPodSample_Update(t *testing.T) {
	const (
		podName = "pod-0"
		podUID  = "uid-0"
	)
	t0 := time.Now()

	tests := []struct {
		name    string
		updates []struct {
			at  time.Duration
			pod util.Pod
		}
		wantPending   int
		wantErr       bool
		wantSchedule  time.Duration
		wantPodSetup  time.Duration
		wantStart     time.Duration
		wantReadiness time.Duration
		wantReady     time.Duration
	}{
		{
			name: "scheduled then pod setup then running then ready",
			updates: []struct {
				at  time.Duration
				pod util.Pod
			}{
				{
					at: 40 * time.Millisecond,
					pod: func() util.Pod {
						var p util.Pod
						p.Metadata.Name = podName
						p.Metadata.UID = podUID
						p.Status.Conditions = []util.PodCondition{{Type: conditionTypePodScheduled, Status: util.ConditionTrue}}
						return p
					}(),
				},
				{
					at: 200 * time.Millisecond,
					pod: func() util.Pod {
						var p util.Pod
						p.Metadata.Name = podName
						p.Metadata.UID = podUID
						p.Status.Conditions = []util.PodCondition{{Type: conditionTypePodReadyToStartContainers, Status: util.ConditionTrue}}
						return p
					}(),
				},
				{
					at: 800 * time.Millisecond,
					pod: func() util.Pod {
						var p util.Pod
						p.Metadata.Name = podName
						p.Metadata.UID = podUID
						p.Status.Phase = util.PodRunning
						p.Status.ContainerStatuses = []util.ContainerStatus{{Name: "app"}}
						p.Status.ContainerStatuses[0].State.Running = &struct {
							StartedAt time.Time `json:"startedAt"`
						}{StartedAt: t0.Add(800 * time.Millisecond)}
						return p
					}(),
				},
				{
					at: 1200 * time.Millisecond,
					pod: func() util.Pod {
						var p util.Pod
						p.Metadata.Name = podName
						p.Metadata.UID = podUID
						p.Status.Phase = util.PodRunning
						p.Status.Conditions = []util.PodCondition{{Type: util.ConditionReady, Status: util.ConditionTrue}}
						return p
					}(),
				},
			},
			wantPending:   0,
			wantSchedule:  40 * time.Millisecond,
			wantPodSetup:  160 * time.Millisecond,
			wantStart:     800 * time.Millisecond,
			wantReadiness: 400 * time.Millisecond,
			wantReady:     1200 * time.Millisecond,
		},
		{
			name: "added watch event anchors per pod baseline",
			updates: []struct {
				at  time.Duration
				pod util.Pod
			}{
				{
					at: 2000 * time.Millisecond,
					pod: func() util.Pod {
						var p util.Pod
						p.Metadata.Name = podName
						p.Metadata.UID = podUID
						return p
					}(),
				},
				{
					at: 2050 * time.Millisecond,
					pod: func() util.Pod {
						var p util.Pod
						p.Metadata.Name = podName
						p.Metadata.UID = podUID
						p.Status.Conditions = []util.PodCondition{{Type: conditionTypePodScheduled, Status: util.ConditionTrue}}
						return p
					}(),
				},
				{
					at: 2150 * time.Millisecond,
					pod: func() util.Pod {
						var p util.Pod
						p.Metadata.Name = podName
						p.Metadata.UID = podUID
						p.Status.Conditions = []util.PodCondition{{Type: conditionTypePodReadyToStartContainers, Status: util.ConditionTrue}}
						return p
					}(),
				},
				{
					at: 2500 * time.Millisecond,
					pod: func() util.Pod {
						var p util.Pod
						p.Metadata.Name = podName
						p.Metadata.UID = podUID
						p.Status.Phase = util.PodRunning
						p.Status.ContainerStatuses = []util.ContainerStatus{{Name: "app"}}
						p.Status.ContainerStatuses[0].State.Running = &struct {
							StartedAt time.Time `json:"startedAt"`
						}{StartedAt: t0.Add(2500 * time.Millisecond)}
						return p
					}(),
				},
				{
					at: 2800 * time.Millisecond,
					pod: func() util.Pod {
						var p util.Pod
						p.Metadata.Name = podName
						p.Metadata.UID = podUID
						p.Status.Phase = util.PodRunning
						p.Status.Conditions = []util.PodCondition{{Type: util.ConditionReady, Status: util.ConditionTrue}}
						return p
					}(),
				},
			},
			wantPending:   0,
			wantSchedule:  50 * time.Millisecond,
			wantPodSetup:  100 * time.Millisecond,
			wantStart:     500 * time.Millisecond,
			wantReadiness: 300 * time.Millisecond,
			wantReady:     800 * time.Millisecond,
		},
		{
			name: "ready without prior running event sets start cost",
			updates: []struct {
				at  time.Duration
				pod util.Pod
			}{
				{
					at: 500 * time.Millisecond,
					pod: func() util.Pod {
						var p util.Pod
						p.Metadata.Name = podName
						p.Status.Phase = util.PodRunning
						p.Status.Conditions = []util.PodCondition{{Type: util.ConditionReady, Status: util.ConditionTrue}}
						return p
					}(),
				},
			},
			wantPending: 0,
			wantStart:   500 * time.Millisecond,
			wantReady:   500 * time.Millisecond,
		},
		{
			name: "image pull failure",
			updates: []struct {
				at  time.Duration
				pod util.Pod
			}{
				{
					at: 300 * time.Millisecond,
					pod: func() util.Pod {
						var p util.Pod
						p.Metadata.Name = podName
						p.Status.ContainerStatuses = []util.ContainerStatus{{Name: "app"}}
						p.Status.ContainerStatuses[0].State.Waiting = &struct {
							Reason  string `json:"reason"`
							Message string `json:"message"`
						}{Reason: "ErrImagePull", Message: "404 not found"}
						return p
					}(),
				},
			},
			wantPending: 0,
			wantErr:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := &PodSample{Name: podName, Node: "worker-1", Image: "nginx:nydus-v3"}
			pending := map[string]*PodSample{s.Name: s}
			for _, u := range tc.updates {
				if s.update(u.pod, t0, t0.Add(u.at)) {
					delete(pending, s.Name)
				}
			}

			if len(pending) != tc.wantPending {
				t.Fatalf("len(pending) = %d, want %d", len(pending), tc.wantPending)
			}
			if tc.wantErr {
				if s.Err == nil {
					t.Fatal("expected error on pod sample")
				}
				return
			}
			if s.Err != nil || s.ScheduleCost != tc.wantSchedule || s.PodSetupCost != tc.wantPodSetup || s.StartCost != tc.wantStart || s.ReadinessCost != tc.wantReadiness || s.ReadyCost != tc.wantReady {
				t.Errorf("sample = %+v, want schedule=%v podSetup=%v start=%v readiness=%v ready=%v",
					s, tc.wantSchedule, tc.wantPodSetup, tc.wantStart, tc.wantReadiness, tc.wantReady)
			}
		})
	}
}

func TestPodSample_PodFailure(t *testing.T) {
	tests := []struct {
		name    string
		podJSON string
		wantErr bool
	}{
		{
			name:    "container creating is not a failure",
			podJSON: `{"status":{"phase":"Pending","containerStatuses":[{"state":{"waiting":{"reason":"ContainerCreating"}}}]}}`,
			wantErr: false,
		},
		{
			name:    "kubelet rejected pod with reason",
			podJSON: `{"status":{"phase":"Failed","reason":"OutOfcpu","message":"insufficient cpu"}}`,
			wantErr: true,
		},
		{
			name:    "failed phase with terminated container",
			podJSON: `{"status":{"phase":"Failed","containerStatuses":[{"state":{"terminated":{"reason":"Error","exitCode":1,"message":"boom"}}}]}}`,
			wantErr: true,
		},
		{
			name:    "failed phase without reason or status",
			podJSON: `{"status":{"phase":"Failed"}}`,
			wantErr: true,
		},
		{
			name:    "crashloop waiting reason",
			podJSON: `{"status":{"phase":"Running","containerStatuses":[{"state":{"waiting":{"reason":"CrashLoopBackOff","message":"back-off"}}}]}}`,
			wantErr: true,
		},
		{
			name:    "non-zero terminated exit code",
			podJSON: `{"status":{"phase":"Running","containerStatuses":[{"state":{"terminated":{"reason":"OOMKilled","exitCode":137}}}]}}`,
			wantErr: true,
		},
	}

	s := &PodSample{}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var p util.Pod
			if err := json.Unmarshal([]byte(tc.podJSON), &p); err != nil {
				t.Fatalf("unmarshal pod: %v", err)
			}
			if err := s.podFailure(p); (err != nil) != tc.wantErr {
				t.Errorf("podFailure() = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestPodSamples_PassedAndCosts(t *testing.T) {
	tests := []struct {
		name     string
		total    int
		failed   int
		wantPass bool
	}{
		{name: "empty fails", total: 0, failed: 0, wantPass: false},
		{name: "all succeeded passes", total: 20, failed: 0, wantPass: true},
		{name: "exact 1 percent fails threshold", total: 100, failed: 1, wantPass: false},
		{name: "below 1 percent passes", total: 101, failed: 1, wantPass: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			samples := make(PodSamples, 0, tc.total)
			for i := range tc.total {
				s := &PodSample{}
				if i < tc.failed {
					s.Err = errors.New("failed")
				}
				samples = append(samples, s)
			}
			if got := samples.Passed(); got != tc.wantPass {
				t.Errorf("Passed() = %v, want %v", got, tc.wantPass)
			}
		})
	}

	samples := PodSamples{
		{HasSchedule: true, ScheduleCost: 25 * time.Millisecond, HasPull: true, PullCost: 300 * time.Millisecond, PullWaitCost: 0},
		{HasSchedule: true, ScheduleCost: 15 * time.Millisecond, HasPull: true, PullCost: 100 * time.Millisecond, PullWaitCost: 300 * time.Millisecond},
		{HasPull: true, AlreadyPresent: true, PullCost: 0},
		{HasPull: true, PullCost: 50 * time.Millisecond, Err: errors.New("pull error")},
	}
	wantSchedule := []time.Duration{15 * time.Millisecond, 25 * time.Millisecond}
	if got := samples.ScheduleCosts(); !slices.Equal(got, wantSchedule) {
		t.Errorf("ScheduleCosts() = %v, want %v", got, wantSchedule)
	}
	wantWait := []time.Duration{0, 300 * time.Millisecond}
	if got := samples.PullWaitCosts(); !slices.Equal(got, wantWait) {
		t.Errorf("PullWaitCosts() = %v, want %v", got, wantWait)
	}
}
