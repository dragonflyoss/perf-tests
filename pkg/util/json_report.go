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
	"fmt"
	"os"
	"time"
)

// JSONReport is the report of a download benchmark in raw units, for machines to read.
type JSONReport struct {
	// Bench is the name of the benchmark, e.g. file-bench.
	Bench string `json:"bench"`

	// File is the downloaded file.
	File string `json:"file"`

	// URL is the download URL.
	URL string `json:"url"`

	// Pod is the peer pod the downloads ran in, empty when they ran on many peers.
	Pod string `json:"pod,omitempty"`

	// Mode is the mode of the benchmark, empty when it has none.
	Mode string `json:"mode,omitempty"`

	// ElapsedSeconds is the wall-clock time of the downloads in seconds.
	ElapsedSeconds float64 `json:"elapsed_seconds"`

	// Total is the number of downloads.
	Total int `json:"total"`

	// Succeeded is the number of successful downloads.
	Succeeded int `json:"succeeded"`

	// Failed is the number of failed downloads.
	Failed int `json:"failed"`

	// LatencyMs are the TrendStats of the successful downloads in milliseconds, null when none succeeded.
	LatencyMs *JSONLatency `json:"latency_ms"`

	// TrafficBytes is the traffic read from Sampled of the Members, it leaves out the others.
	TrafficBytes JSONTraffic `json:"traffic_bytes"`

	// Sampled is the number of peers whose metrics were read before and after the downloads.
	Sampled int `json:"sampled"`

	// Members is the number of peers whose metrics were to be read.
	Members int `json:"members"`

	// Passed reports whether the failed download rate is below FailedRateThreshold.
	Passed bool `json:"passed"`

	// Downloads is every download, one per peer or dfget.
	Downloads []JSONDownload `json:"downloads"`
}

// JSONLatency are the TrendStats in milliseconds.
type JSONLatency struct {
	Min float64 `json:"min"`
	Avg float64 `json:"avg"`
	Med float64 `json:"med"`
	P90 float64 `json:"p90"`
	P95 float64 `json:"p95"`
	P99 float64 `json:"p99"`
	Max float64 `json:"max"`
}

// JSONTraffic is the download traffic by type in bytes.
type JSONTraffic struct {
	Total        uint64 `json:"total"`
	BackToSource uint64 `json:"back_to_source"`
	RemotePeer   uint64 `json:"remote_peer"`
	LocalPeer    uint64 `json:"local_peer"`
}

// JSONDownload is one download, its cost runs until the failure for a failed one.
type JSONDownload struct {
	Peer   string  `json:"peer"`
	CostMs float64 `json:"cost_ms"`
	Error  string  `json:"error,omitempty"`
}

// NewJSONReport creates the JSON report of the downloads, the caller fills in what is specific to the benchmark.
func NewJSONReport(bench string, downloads Downloads, traffic Traffic, sampled, members int, elapsed time.Duration) *JSONReport {
	succeeded := downloads.Succeeded()
	report := &JSONReport{
		Bench:          bench,
		ElapsedSeconds: elapsed.Seconds(),
		Total:          len(downloads),
		Succeeded:      succeeded,
		Failed:         len(downloads) - succeeded,
		TrafficBytes: JSONTraffic{
			Total:        traffic.Total(),
			BackToSource: traffic.BackToSource,
			RemotePeer:   traffic.RemotePeer,
			LocalPeer:    traffic.LocalPeer,
		},
		Sampled:   sampled,
		Members:   members,
		Passed:    downloads.Passed(),
		Downloads: make([]JSONDownload, 0, len(downloads)),
	}

	if costs := downloads.Costs(); len(costs) > 0 {
		t := trends(costs)
		report.LatencyMs = &JSONLatency{
			Min: milliseconds(t[0]), Avg: milliseconds(t[1]), Med: milliseconds(t[2]),
			P90: milliseconds(t[3]), P95: milliseconds(t[4]), P99: milliseconds(t[5]), Max: milliseconds(t[6]),
		}
	}

	for _, download := range downloads {
		d := JSONDownload{Peer: download.Peer, CostMs: milliseconds(download.Cost)}
		if download.Err != nil {
			d.Error = download.Err.Error()
		}

		report.Downloads = append(report.Downloads, d)
	}

	return report
}

// Write writes the report as indented JSON to the file.
func (r *JSONReport) Write(path string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}

	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write JSON report to %s: %w", path, err)
	}

	return nil
}

// milliseconds returns the duration in milliseconds.
func milliseconds(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}
