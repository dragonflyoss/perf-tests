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

package nydus

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestCache_Evict(t *testing.T) {
	tests := []struct {
		name        string
		setup       func(*testing.T) string
		wantEvicted int
		wantSkipped int
		wantBytes   bool
		wantGone    []string
		wantKept    []string
	}{
		{
			name: "missing cache dir returns zero summary",
			setup: func(t *testing.T) string {
				return filepath.Join(t.TempDir(), "does-not-exist")
			},
		},
		{
			name: "evicts unlocked blobs skips locked blobs and ignores unrelated entries",
			setup: func(t *testing.T) string {
				dir := t.TempDir()
				if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o700); err != nil {
					t.Fatal(err)
				}
				files := map[string]int{
					"blob-free.group.map":     64,
					"blob-free.blob.data":     4096,
					"blob-free.blob.meta":     128,
					"blob-free.prefetch.lock": 0,
					"blob-free.gc.lock":       0,
					".blob-meta-stale.tmp":    32,
					"blob-busy.group.map":     64,
					"blob-busy.blob.data":     4096,
					"unrelated.txt":           16,
				}
				for name, size := range files {
					if err := os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o600); err != nil {
						t.Fatal(err)
					}
				}

				busyLock, err := os.OpenFile(filepath.Join(dir, "blob-busy.gc.lock"), os.O_CREATE|os.O_RDWR, 0o600)
				if err != nil {
					t.Fatal(err)
				}
				if err := unix.Flock(int(busyLock.Fd()), unix.LOCK_SH); err != nil {
					_ = busyLock.Close()
					t.Fatalf("flock shared: %v", err)
				}
				t.Cleanup(func() {
					_ = unix.Flock(int(busyLock.Fd()), unix.LOCK_UN)
					_ = busyLock.Close()
				})

				return dir
			},
			wantEvicted: 1,
			wantSkipped: 1,
			wantBytes:   true,
			wantGone:    []string{"blob-free.blob.data", ".blob-meta-stale.tmp"},
			wantKept:    []string{"blob-busy.blob.data", "unrelated.txt", "subdir"},
		},
		{
			name: "hard-linked blob meta frees zero bytes",
			setup: func(t *testing.T) string {
				dir := t.TempDir()
				otherDir := t.TempDir()
				metaPath := filepath.Join(dir, "blob-linked.blob.meta")
				if err := os.WriteFile(metaPath, make([]byte, 4096), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(metaPath, filepath.Join(otherDir, "blob-linked.blob.meta")); err != nil {
					t.Fatal(err)
				}
				return dir
			},
			wantEvicted: 1,
			wantSkipped: 0,
			wantBytes:   false,
			wantGone:    []string{"blob-linked.blob.meta"},
		},
		{
			name: "descends into cache subdir when given snapshotter root dir",
			setup: func(t *testing.T) string {
				root := t.TempDir()
				cacheDir := filepath.Join(root, "cache")
				if err := os.Mkdir(cacheDir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(cacheDir, "blob-root.blob.data"), make([]byte, 4096), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "metadata.db"), []byte("keep"), 0o600); err != nil {
					t.Fatal(err)
				}
				return root
			},
			wantEvicted: 1,
			wantSkipped: 0,
			wantBytes:   true,
			wantGone:    []string{filepath.Join("cache", "blob-root.blob.data")},
			wantKept:    []string{"metadata.db"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := tc.setup(t)
			summary, err := NewCache(dir).Evict()
			if err != nil {
				t.Fatalf("Evict() error = %v", err)
			}
			if summary.EvictedBlobs != tc.wantEvicted || summary.SkippedBlobs != tc.wantSkipped || (summary.EvictedBytes > 0) != tc.wantBytes {
				t.Fatalf("summary = %+v, want evicted=%d skipped=%d hasBytes=%v", summary, tc.wantEvicted, tc.wantSkipped, tc.wantBytes)
			}
			for _, f := range tc.wantGone {
				if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
					t.Errorf("%s still exists", f)
				}
			}
			for _, f := range tc.wantKept {
				if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
					t.Errorf("%s was removed: %v", f, err)
				}
			}
		})
	}
}
