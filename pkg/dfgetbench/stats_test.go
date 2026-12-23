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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dragonflyoss/perf-tests/pkg/util"
)

func TestStats(t *testing.T) {
	stats := NewStats()
	if stats.GetResult() != nil {
		t.Fatal("GetResult() = non-nil before the benchmark ran, want nil")
	}

	if err := stats.PrettyPrint(); err == nil {
		t.Fatal("PrettyPrint() expected error without result")
	}

	path := filepath.Join(t.TempDir(), "report.json")
	if err := stats.WriteJSON(path); err == nil {
		t.Fatal("WriteJSON() expected error without result")
	}

	stats.SetResult(&Result{
		File:      "1g",
		URL:       "http://file-server.dragonfly-system.svc/1g",
		Pod:       "client-1",
		Mode:      ModeRepeat,
		Downloads: util.Downloads{{Peer: "client-1", Cost: time.Second}},
		Traffic:   util.Traffic{BackToSource: 1 << 30},
		Sampled:   1,
		Elapsed:   2 * time.Second,
	})
	if got := stats.GetResult(); got == nil || got.File != "1g" {
		t.Fatalf("GetResult() = %v, want the 1g result", got)
	}

	if err := stats.PrettyPrint(); err != nil {
		t.Fatalf("PrettyPrint() error = %v", err)
	}

	if err := stats.WriteJSON(path); err != nil {
		t.Fatalf("WriteJSON() error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{`"bench": "dfget-bench"`, `"file": "1g"`, `"pod": "client-1"`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("WriteJSON() wrote %s, want it to contain %s", data, want)
		}
	}
}
