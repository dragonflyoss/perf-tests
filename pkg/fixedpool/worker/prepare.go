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

package worker

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/dragonflyoss/perf-tests/pkg/config"
	"github.com/dragonflyoss/perf-tests/pkg/fixedpool/contract"
	"github.com/dragonflyoss/perf-tests/pkg/fixedpool/plan"
)

type Spec struct {
	BaseURL          string            `json:"base_url"`
	RunID            string            `json:"run_id,omitempty"`
	WorkerID         uint64            `json:"worker_id"`
	PlanID           string            `json:"plan_id"`
	ManifestID       string            `json:"manifest_id"`
	Manifest         string            `json:"manifest"`
	Shard            string            `json:"shard"`
	RegionCount      uint64            `json:"region_count"`
	RangeBytes       uint64            `json:"range_bytes"`
	RegionsPerObject uint64            `json:"regions_per_object"`
	Proxy            string            `json:"proxy"`
	Headers          map[string]string `json:"headers"`
	Rate             uint64            `json:"rate"`
	DurationMS       int64             `json:"duration_ms"`
	TimeoutMS        int64             `json:"timeout_ms"`
	GracefulStopMS   int64             `json:"graceful_stop_ms"`
	PreAllocatedVUs  uint64            `json:"pre_allocated_vus"`
	MaxVUs           uint64            `json:"max_vus"`
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func validateConfig(e *config.FixedPoolWorkerConfig) error {
	for _, field := range []struct{ name, value string }{
		{"MANIFEST", e.Manifest}, {"PLAN", e.Plan},
		{"SOURCE_BASE_URL", e.SourceBaseURL}, {"HTTP_PROXY", e.Proxy},
	} {
		if field.value == "" {
			return fmt.Errorf("%s is required", field.name)
		}
	}
	baseURL, err := contract.NormalizeBaseURL(e.SourceBaseURL)
	if err != nil {
		return fmt.Errorf("SOURCE_BASE_URL=%q: %w", e.SourceBaseURL, err)
	}
	e.SourceBaseURL = baseURL
	if _, err := contract.ParseProxyURL(e.Proxy); err != nil {
		return fmt.Errorf("HTTP_PROXY: %w", err)
	}
	for _, field := range []struct {
		name            string
		value, min, max uint64
	}{
		{"RATE", e.Rate, 1, contract.MaxRate},
		{"WORKER_ID", e.WorkerID, 0, contract.MaxRegions},
		{"PRE_ALLOCATED_VUS", e.PreAllocatedVUs, 1, contract.MaxRate},
		{"MAX_VUS", e.MaxVUs, 1, contract.MaxRate},
	} {
		// The RATE environment variable is mandatory; if it's not set, its default value falls outside an acceptable range.
		// The other environment variables are optional; if left unset, they will default to values ​​that fall within an acceptable range
		if field.value < field.min || field.value > field.max {
			return fmt.Errorf("%s: expected %d..%d, actual %d", field.name, field.min, field.max, field.value)
		}
	}
	const maxDuration = time.Duration(1<<63 - 1)
	for _, field := range []struct {
		name            string
		value, min, max time.Duration
	}{
		{"DURATION", e.Duration, time.Second, maxDuration},
		{"TIMEOUT", e.Timeout, time.Millisecond, maxDuration - 5*time.Second},
		{"GRACEFUL_STOP", e.GracefulStop, time.Millisecond, maxDuration},
	} {
		if field.value < field.min || field.value > field.max || field.value%time.Millisecond != 0 {
			return fmt.Errorf("%s: expected %s..%s in whole milliseconds, actual %s", field.name, field.min, field.max, field.value)
		}
	}
	if e.RunID != "" && !identifier.MatchString(e.RunID) {
		return fmt.Errorf("RUN_ID: expected 1..128 ASCII letters/digits/._-, starting with a letter or digit, actual %q", e.RunID)
	}
	if e.MaxVUs < e.PreAllocatedVUs {
		return fmt.Errorf("MAX_VUS: expected >= PRE_ALLOCATED_VUS=%d, actual %d", e.PreAllocatedVUs, e.MaxVUs)
	}
	if e.GracefulStop <= e.Timeout {
		return fmt.Errorf("GRACEFUL_STOP: expected > TIMEOUT=%s, actual %s", e.Timeout, e.GracefulStop)
	}
	return nil
}

func PrepareInput(ctx context.Context, e config.FixedPoolWorkerConfig) (Spec, error) {
	if err := validateConfig(&e); err != nil {
		return Spec{}, contract.Tag(contract.InputInvalid, err)
	}
	manifestPath, err := filepath.Abs(e.Manifest)
	if err != nil {
		return Spec{}, err
	}
	m, manifestRaw, err := contract.ReadManifest(manifestPath)
	if err != nil {
		return Spec{}, err
	}
	manifestID := contract.Digest(manifestRaw)
	p, planRaw, err := plan.LoadWorker(ctx, e.Plan, m, manifestID, e.WorkerID)
	if err != nil {
		return Spec{}, err
	}
	shard := p.Shards[e.WorkerID]
	shardPath, err := filepath.Abs(filepath.Join(filepath.Dir(e.Plan), shard.Path))
	if err != nil {
		return Spec{}, err
	}
	counts := make([]uint64, len(p.Shards))
	for i, s := range p.Shards {
		counts[i] = s.RegionCount
	}
	rates, err := allocateRates(counts, e.Rate)
	if err != nil {
		return Spec{}, contract.Tag(contract.InputInvalid, err)
	}
	headers := map[string]string{}
	for key, value := range contract.FixedHeaders() {
		headers[key] = value[0]
	}
	spec := Spec{
		BaseURL:          e.SourceBaseURL,
		RunID:            e.RunID,
		WorkerID:         e.WorkerID,
		PlanID:           contract.Digest(planRaw),
		ManifestID:       manifestID,
		Manifest:         manifestPath,
		Shard:            shardPath,
		RegionCount:      shard.RegionCount,
		RangeBytes:       p.RangeBytes,
		RegionsPerObject: p.RegionsPerObject,
		Proxy:            e.Proxy,
		Headers:          headers,
		Rate:             rates[e.WorkerID],
		DurationMS:       e.Duration.Milliseconds(),
		TimeoutMS:        e.Timeout.Milliseconds(),
		GracefulStopMS:   e.GracefulStop.Milliseconds(),
		PreAllocatedVUs:  e.PreAllocatedVUs,
		MaxVUs:           e.MaxVUs,
	}
	_, _ = fmt.Printf("fixed-pool inputs checked\n"+
		"  Dataset: path=%q sha256=%s B=%d N=%d source=%q\n"+
		"  Plan: path=%q sha256=%s R=%d W=%d regions=%d\n"+
		"  Target: proxy=%q\n"+
		"  Worker: id=%d shard=%q sha256=%s regions=%d\n"+
		"  Load: total_rate=%d local_rate=%d duration=%s timeout=%s graceful_stop=%s pre_allocated_vus=%d max_vus=%d\n",
		manifestPath, manifestID, m.ObjectSize, m.ObjectCount, e.SourceBaseURL,
		e.Plan, spec.PlanID, p.RangeBytes, p.WorkerCount, p.RegionCount,
		e.Proxy, e.WorkerID, shardPath, shard.SHA256, spec.RegionCount,
		e.Rate, spec.Rate, e.Duration, e.Timeout, e.GracefulStop, e.PreAllocatedVUs, e.MaxVUs,
	)
	if e.RunID != "" {
		_, _ = fmt.Printf("  Run ID: %s\n", e.RunID)
	}
	return spec, nil
}

// allocateRates uses inputs checked by validateConfig and plan.LoadWorker.
// Assign remaining units before rejecting a zero rate.
// Premature rejection after floor() would incorrectly reject M=3,W=2,RATE=2.
func allocateRates(counts []uint64, totalRate uint64) ([]uint64, error) {
	if totalRate < uint64(len(counts)) {
		return nil, fmt.Errorf("total RATE: expected at least worker_count=%d, actual %d", len(counts), totalRate)
	}
	var total uint64
	for _, count := range counts {
		total += count
	}
	type remainder struct {
		id    int
		value uint64
	}
	order := make([]remainder, len(counts))
	rates := make([]uint64, len(counts))
	left := totalRate
	for i, count := range counts {
		product := totalRate * count
		rates[i] = product / total
		left -= rates[i]
		order[i] = remainder{id: i, value: product % total}
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].value == order[j].value {
			return order[i].id < order[j].id
		}
		return order[i].value > order[j].value
	})
	for i := uint64(0); i < left; i++ {
		rates[order[i].id]++
	}
	for _, rate := range rates {
		if rate == 0 {
			return nil, fmt.Errorf("RATE allocation leaves a worker below 1 req/s")
		}
	}
	return rates, nil
}
