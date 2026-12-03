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
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dragonflyoss/perf-tests/pkg/config"
	"github.com/dragonflyoss/perf-tests/pkg/fixedpool/contract"
)

const (
	sourceBaseURL = "http://origin.test"
	proxyURL      = "http://seed.test:4001"
)

func TestWorkerConfigRejections(t *testing.T) {
	base := config.New().FixedPool.Worker
	base.Manifest, base.Plan = "manifest.json", "request-plan.json"
	base.SourceBaseURL, base.Proxy = sourceBaseURL, proxyURL
	base.Rate, base.GracefulStop = 100, 35*time.Second
	for _, test := range []struct {
		name   string
		change func(*config.FixedPoolWorkerConfig)
	}{
		{"MANIFEST", func(c *config.FixedPoolWorkerConfig) { c.Manifest = "" }},
		{"PLAN", func(c *config.FixedPoolWorkerConfig) { c.Plan = "" }},
		{"SOURCE_BASE_URL", func(c *config.FixedPoolWorkerConfig) { c.SourceBaseURL = "https://unsupported.test" }},
		{"HTTP_PROXY", func(c *config.FixedPoolWorkerConfig) { c.Proxy = "http://seed.test:0" }},
		{"RATE", func(c *config.FixedPoolWorkerConfig) { c.Rate = 0 }},
		{"RATE", func(c *config.FixedPoolWorkerConfig) { c.Rate = contract.MaxRate + 1 }},
		{"WORKER_ID", func(c *config.FixedPoolWorkerConfig) { c.WorkerID = contract.MaxRegions + 1 }},
		{"PRE_ALLOCATED_VUS", func(c *config.FixedPoolWorkerConfig) { c.PreAllocatedVUs = 0 }},
		{"MAX_VUS", func(c *config.FixedPoolWorkerConfig) { c.MaxVUs = contract.MaxRate + 1 }},
		{"MAX_VUS", func(c *config.FixedPoolWorkerConfig) { c.MaxVUs = c.PreAllocatedVUs - 1 }},
		{"DURATION", func(c *config.FixedPoolWorkerConfig) { c.Duration = 999 * time.Millisecond }},
		{"DURATION", func(c *config.FixedPoolWorkerConfig) { c.Duration = time.Second + time.Microsecond }},
		{"TIMEOUT", func(c *config.FixedPoolWorkerConfig) { c.Timeout = 0 }},
		{"TIMEOUT", func(c *config.FixedPoolWorkerConfig) { c.Timeout = time.Duration(1<<63 - 1) }},
		{"GRACEFUL_STOP", func(c *config.FixedPoolWorkerConfig) { c.GracefulStop = 0 }},
		{"GRACEFUL_STOP", func(c *config.FixedPoolWorkerConfig) { c.GracefulStop = c.Timeout }},
		{"RUN_ID", func(c *config.FixedPoolWorkerConfig) { c.RunID = "../x" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := base
			test.change(&input)
			_, err := PrepareInput(context.Background(), input)
			if contract.ErrorCode(err) != contract.InputInvalid || !strings.Contains(err.Error(), test.name) {
				t.Fatalf("expected %s rejection before reading inputs, actual %v", test.name, err)
			}
			if test.name == "SOURCE_BASE_URL" && !strings.Contains(err.Error(), input.SourceBaseURL) {
				t.Fatalf("source error omitted the actual value %q: %v", input.SourceBaseURL, err)
			}
		})
	}
}

func save(t *testing.T, name string, value any) []byte {
	t.Helper()
	raw, err := contract.Encode(value)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(name, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return raw
}
func TestPreparedInputsAreBoundAndLocalShardOnly(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	m := contract.Manifest{SchemaVersion: 1, ObjectSize: 64, ObjectCount: 2}
	for i, ch := range []string{"a", "b"} {
		sha := strings.Repeat(ch, 64)
		m.Objects = append(m.Objects, contract.Object{ID: uint64(i), SHA256: sha})
	}
	manifestPath := filepath.Join(dir, "manifest.json")
	manifestRaw := save(t, manifestPath, m)
	manifestID := contract.Digest(manifestRaw)
	if err := os.Mkdir(filepath.Join(dir, "shards"), 0700); err != nil {
		t.Fatal(err)
	}
	shardPath := filepath.Join(dir, "shards/1.json")
	shardRaw := save(t, shardPath, []uint32{2, 0, 5, 1})
	p := contract.Plan{
		SchemaVersion: 1, ManifestSHA256: manifestID, RangeBytes: 16,
		RegionsPerObject: 4, RegionCount: 8, WorkerCount: 2,
		Shards: []contract.Shard{
			{WorkerID: 0, RegionCount: 4, Path: "shards/0.json", SHA256: strings.Repeat("c", 64)},
			{WorkerID: 1, RegionCount: 4, Path: "shards/1.json", SHA256: contract.Digest(shardRaw)},
		},
	}
	planPath := filepath.Join(dir, "request-plan.json")
	planRaw := save(t, planPath, p)
	env := config.New().FixedPool.Worker
	env.Manifest, env.Plan = manifestPath, planPath
	env.SourceBaseURL, env.Proxy = sourceBaseURL, proxyURL
	env.WorkerID, env.Rate, env.GracefulStop = 1, 17, 35*time.Second
	spec, err := PrepareInput(ctx, env)
	if err != nil {
		t.Fatal(err)
	}
	if spec.BaseURL != sourceBaseURL || spec.Proxy != proxyURL ||
		spec.Manifest != manifestPath || spec.ManifestID != manifestID ||
		spec.Shard != shardPath || spec.Rate != 8 || spec.RegionCount != 4 ||
		spec.WorkerID != 1 || spec.PlanID != contract.Digest(planRaw) {
		t.Fatalf("%+v", spec)
	}
}

func TestAllocateRates(t *testing.T) {
	for _, test := range []struct {
		counts []uint64
		rate   uint64
		want   []uint64
	}{
		{[]uint64{3, 3, 2}, 100, []uint64{38, 37, 25}},
		{[]uint64{2, 1}, 2, []uint64{1, 1}},
		{[]uint64{1, 1, 1}, 5, []uint64{2, 2, 1}},
		{[]uint64{1}, 1, []uint64{1}},
		{[]uint64{1 << 31, 1<<31 - 1}, contract.MaxRate, []uint64{1 << 30, 1<<30 - 1}},
	} {
		got, err := allocateRates(test.counts, test.rate)
		if err != nil || !reflect.DeepEqual(got, test.want) {
			t.Fatalf("counts=%v rate=%d: %v %v", test.counts, test.rate, got, err)
		}
	}
	for _, test := range []struct {
		counts []uint64
		rate   uint64
	}{
		{[]uint64{2, 1}, 1}, {[]uint64{3, 1}, 2},
	} {
		if _, err := allocateRates(test.counts, test.rate); err == nil {
			t.Fatalf("accepted rate %v/%d", test.counts, test.rate)
		}
	}
}
