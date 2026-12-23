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

package dfgetbench

import (
	"errors"
	"fmt"
	"time"

	"github.com/dragonflyoss/perf-tests/pkg/util"
	humanize "github.com/dustin/go-humanize"
)

// Stats represents the statistics of the benchmark.
type Stats interface {
	// SetResult records the result of the benchmark.
	SetResult(*Result)

	// GetResult returns the result of the benchmark, nil before it ran.
	GetResult() *Result

	// PrettyPrint prints the report of the benchmark.
	PrettyPrint() error

	// WriteJSON writes the report of the benchmark as JSON to the file.
	WriteJSON(path string) error
}

// stats implements the Stats interface.
type stats struct {
	// result stores the result of the benchmark.
	result *Result
}

// Result represents the concurrent dfget downloads of the file on the peer.
type Result struct {
	// File is the downloaded file.
	File string

	// URL is the download URL of the first dfget, the others differ by uuid in the random mode.
	URL string

	// Pod is the peer pod the dfget ran in.
	Pod string

	// Mode is the mode of the benchmark, repeat or random.
	Mode string

	// Downloads is the download of every dfget.
	Downloads util.Downloads

	// Traffic is the traffic of the peer during the benchmark, zero unless Sampled.
	Traffic util.Traffic

	// Sampled is the number of peers whose metrics were read before and after the benchmark, 1 or 0.
	Sampled int

	// Elapsed is the wall-clock time of the downloads, the metrics collection left out.
	Elapsed time.Duration
}

// NewStats creates a new Stats instance.
func NewStats() Stats {
	return &stats{}
}

// SetResult records the result of the benchmark.
func (s *stats) SetResult(result *Result) {
	s.result = result
}

// GetResult returns the result of the benchmark, nil before it ran.
func (s *stats) GetResult() *Result {
	return s.result
}

// PrettyPrint prints the report of the benchmark.
func (s *stats) PrettyPrint() error {
	result := s.result
	if result == nil {
		return errors.New("no result")
	}

	downloads, traffic := result.Downloads, result.Traffic
	total, succeeded := len(downloads), downloads.Succeeded()
	failed := total - succeeded

	report := util.NewReport("dfget-bench")
	report.Row("Run", fmt.Sprintf("%s by %d dfget on %s, %s, %s", result.File, total, result.Pod, result.Mode, util.FormatSeconds(result.Elapsed)))
	report.Row("Target", result.URL)
	report.Blank()
	report.Row("Downloads", fmt.Sprintf("%d total, %d succeeded", total, succeeded))
	report.Row("Failed", fmt.Sprintf("%d of %d (%s)", failed, total, util.FormatPercent(failed, total)))
	report.Blank()
	report.Cells("Latency (ms)", util.TrendStats)
	report.Cells("  download", util.Latencies(downloads.Costs()))
	report.Blank()
	report.Row("Traffic", fmt.Sprintf("%s total, %s back-to-source, %s remote peer, %s local peer",
		humanize.IBytes(traffic.Total()), humanize.IBytes(traffic.BackToSource), humanize.IBytes(traffic.RemotePeer), humanize.IBytes(traffic.LocalPeer)))
	report.Row("Back to source", util.FormatPercent(traffic.BackToSource, traffic.Total()))
	report.Row("Throughput", fmt.Sprintf("%s downloaded by the dfdaemon", util.FormatGbps(traffic.Total(), result.Elapsed)))
	report.Row("Metrics", fmt.Sprintf("%d of 1 peer read", result.Sampled))
	report.Blank()
	report.Row("Result", util.FormatResult(downloads.Passed(), "download"))
	report.Blank()

	return report.Print()
}

// WriteJSON writes the report of the benchmark as JSON to the file.
func (s *stats) WriteJSON(path string) error {
	result := s.result
	if result == nil {
		return errors.New("no result")
	}

	report := util.NewJSONReport("dfget-bench", result.Downloads, result.Traffic, result.Sampled, 1, result.Elapsed)
	report.File, report.URL, report.Pod, report.Mode = result.File, result.URL, result.Pod, result.Mode
	return report.Write(path)
}
