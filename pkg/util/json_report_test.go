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
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNewJSONReport(t *testing.T) {
	downloads := Downloads{
		{Peer: "client-2", Cost: 3 * time.Second},
		{Peer: "client-1", Cost: time.Second},
		{Peer: "client-3", Cost: 10 * time.Second, Err: errors.New("timeout")},
	}
	traffic := Traffic{BackToSource: 1 << 30, RemotePeer: 3 << 29, LocalPeer: 7}

	report := NewJSONReport("file-bench", downloads, traffic, 3, 4, 1500*time.Millisecond)
	if report.Total != 3 || report.Succeeded != 2 || report.Failed != 1 || report.Passed {
		t.Fatalf("counts = %d/%d/%d passed=%v, want 3/2/1 passed=false", report.Total, report.Succeeded, report.Failed, report.Passed)
	}

	if report.ElapsedSeconds != 1.5 {
		t.Fatalf("ElapsedSeconds = %v, want 1.5", report.ElapsedSeconds)
	}

	// The failed download is left out of the latency.
	want := JSONLatency{Min: 1000, Avg: 2000, Med: 1000, P90: 3000, P95: 3000, P99: 3000, Max: 3000}
	if report.LatencyMs == nil || *report.LatencyMs != want {
		t.Fatalf("LatencyMs = %+v, want %+v", report.LatencyMs, want)
	}

	if got := report.TrafficBytes; got.Total != traffic.Total() || got.BackToSource != 1<<30 || got.RemotePeer != 3<<29 || got.LocalPeer != 7 {
		t.Fatalf("TrafficBytes = %+v, want the exact bytes of %+v", got, traffic)
	}

	if len(report.Downloads) != 3 || report.Downloads[2].Error != "timeout" || report.Downloads[2].CostMs != 10000 || report.Downloads[0].Error != "" {
		t.Fatalf("Downloads = %+v, want the downloads in order with the error of client-3", report.Downloads)
	}
}

func TestJSONReportWriteAllFailed(t *testing.T) {
	downloads := Downloads{{Peer: "client-1", Cost: time.Second, Err: errors.New("timeout")}}
	report := NewJSONReport("dfget-bench", downloads, Traffic{}, 0, 1, time.Second)
	report.File, report.URL, report.Pod, report.Mode = "1g", "http://file-server/1g", "client-1", "repeat"

	path := filepath.Join(t.TempDir(), "report.json")
	if err := report.Write(path); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal() error = %v, report:\n%s", err, data)
	}

	// No download succeeded, so there is no latency rather than a latency of zero.
	if latency, ok := got["latency_ms"]; !ok || latency != nil {
		t.Fatalf("latency_ms = %v (present %v), want null", latency, ok)
	}

	if got["bench"] != "dfget-bench" || got["pod"] != "client-1" || got["mode"] != "repeat" || got["sampled"] != float64(0) || got["members"] != float64(1) {
		t.Fatalf("report = %v, want the dfget-bench fields", got)
	}

	if err := report.Write(filepath.Join(t.TempDir(), "missing", "report.json")); err == nil {
		t.Fatal("Write() to a missing directory expected error")
	}
}
