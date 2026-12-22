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
	"fmt"
	"slices"

	"github.com/sirupsen/logrus"
)

const (
	// ConditionReady is the Kubernetes Ready condition type for Nodes and Pods.
	ConditionReady = "Ready"

	// ConditionTrue is the Kubernetes True condition status.
	ConditionTrue = "True"
)

// Node is the subset of a Kubernetes Node read by the benchmarks.
type Node struct {
	// Metadata holds the Kubernetes object name.
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`

	// Spec holds node scheduling state.
	Spec struct {
		Unschedulable bool `json:"unschedulable"`
	} `json:"spec"`

	// Status holds the node readiness conditions.
	Status struct {
		Conditions []NodeCondition `json:"conditions"`
	} `json:"status"`
}

// NodeCondition is the subset of a Kubernetes NodeCondition read by the benchmarks.
type NodeCondition struct {
	// Type is the condition type, e.g. Ready.
	Type string `json:"type"`

	// Status is the condition status, e.g. True, False, Unknown.
	Status string `json:"status"`
}

// IsReady reports whether the node has condition Ready=True.
func (n *Node) IsReady() bool {
	for _, c := range n.Status.Conditions {
		if c.Type == ConditionReady && c.Status == ConditionTrue {
			return true
		}
	}

	return false
}

// IsSchedulable reports whether the node accepts new pods.
func (n *Node) IsSchedulable() bool {
	return !n.Spec.Unschedulable
}

// ListReadyNodes returns the sorted names of all Ready, schedulable nodes matching selector.
func ListReadyNodes(ctx context.Context, selector string) ([]string, error) {
	var args []string
	if selector != "" {
		args = []string{"-l", selector}
	}

	var list struct {
		Items []Node `json:"items"`
	}
	if err := getJSON(ctx, &list, "nodes", args...); err != nil {
		return nil, err
	}

	return selectReadyNodes(list.Items, selector)
}

// selectReadyNodes filters Ready, schedulable nodes and sorts them by name.
func selectReadyNodes(nodes []Node, selector string) ([]string, error) {
	ready := make([]string, 0, len(nodes))
	for i := range nodes {
		if !nodes[i].IsReady() {
			logrus.Warnf("node %s is not ready, skipping", nodes[i].Metadata.Name)
			continue
		}
		if !nodes[i].IsSchedulable() {
			logrus.Warnf("node %s is unschedulable, skipping", nodes[i].Metadata.Name)
			continue
		}

		ready = append(ready, nodes[i].Metadata.Name)
	}
	slices.Sort(ready)

	if len(ready) == 0 {
		return nil, fmt.Errorf("no ready schedulable node found for selector %q", selector)
	}

	return ready, nil
}
