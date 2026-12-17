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
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	// cacheBlobDataSuffix names a blob's sparse decoded data in the cache.
	cacheBlobDataSuffix = ".blob.data"

	// cacheBlobMetaSuffix names a blob's chunk table in the cache.
	cacheBlobMetaSuffix = ".blob.meta"

	// cacheGroupMapSuffix names a blob's chunk group bitmap in the cache.
	cacheGroupMapSuffix = ".group.map"

	// cachePrefetchLockSuffix names the lock a daemon holds while prefetching a blob.
	cachePrefetchLockSuffix = ".prefetch.lock"

	// cacheGCLockSuffix names the lock held shared by active daemons and exclusive by GC.
	cacheGCLockSuffix = ".gc.lock"

	// cacheTempMetaPrefix prefixes temporary blob meta files written into the cache.
	cacheTempMetaPrefix = ".blob-meta-"
)

// blobSuffixes are the cache files of one blob in eviction order: group map
// before data and meta so readiness bits vanish first, and GC lock last while
// its descriptor is still held, matching nydus-snapshotter/internal/gc/blob.go.
var blobSuffixes = []string{
	cacheGroupMapSuffix,
	cacheBlobDataSuffix,
	cacheBlobMetaSuffix,
	cachePrefetchLockSuffix,
	cacheGCLockSuffix,
}

// Cache manages the shared Nydus v3 blob cache directory.
type Cache interface {
	// Evict removes all unlocked blobs in the cache directory and returns a summary.
	Evict() (CacheEvictSummary, error)
}

// cache implements Cache for a single Nydus blob cache directory.
type cache struct {
	// dir is the cache directory.
	dir string
}

// CacheEvictSummary reports what Cache.Evict removed from the Nydus blob cache directory.
type CacheEvictSummary struct {
	// EvictedBlobs is the number of unlocked blobs evicted.
	EvictedBlobs int `json:"evicted_blobs"`

	// EvictedBytes is the allocated disk bytes freed.
	EvictedBytes uint64 `json:"evicted_bytes"`

	// SkippedBlobs is the number of blobs still locked by active daemons.
	SkippedBlobs int `json:"skipped_blobs"`
}

// NewCache creates a Cache for dir.
func NewCache(dir string) Cache {
	return &cache{dir: dir}
}

// Evict removes all unlocked blobs in the cache directory and returns a summary.
func (c *cache) Evict() (CacheEvictSummary, error) {
	dir, blobs, err := c.scan()
	if err != nil {
		return CacheEvictSummary{}, err
	}

	var summary CacheEvictSummary
	for _, b := range blobs {
		evicted, err := b.evict(dir)
		if err != nil {
			return summary, err
		}

		if evicted {
			summary.EvictedBlobs++
			summary.EvictedBytes += b.size
		} else {
			summary.SkippedBlobs++
		}
	}

	return summary, nil
}

// scan groups the cache files by blob and removes stale temporary files.
// When c.dir is the snapshotter root directory containing a cache/ subdirectory
// and no direct blob files, it descends into cache/ automatically.
func (c *cache) scan() (string, []*blob, error) {
	dir := c.dir
	blobs, hasCacheSubdir, err := c.scanDir(dir)
	if err != nil {
		return "", nil, err
	}
	if len(blobs) == 0 && hasCacheSubdir {
		dir = filepath.Join(c.dir, "cache")
		blobs, _, err = c.scanDir(dir)
		if err != nil {
			return "", nil, err
		}
	}

	return dir, blobs, nil
}

// scanDir reads one directory for blob cache files and sweeps stale temporary files.
func (c *cache) scanDir(dir string) ([]*blob, bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}

		return nil, false, fmt.Errorf("read cache dir %q: %w", dir, err)
	}

	hasCacheSubdir := false
	blobsByID := make(map[string]*blob)
	for _, entry := range entries {
		if entry.IsDir() {
			if entry.Name() == "cache" {
				hasCacheSubdir = true
			}
			continue
		}

		path := filepath.Join(dir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}

		if strings.HasPrefix(entry.Name(), cacheTempMetaPrefix) {
			// Best-effort cleanup of stale temporary metadata files left behind by interrupted writes.
			_ = os.Remove(path)
			continue
		}

		id, ok := c.blobIDFromFilename(entry.Name())
		if !ok {
			continue
		}

		if _, ok := blobsByID[id]; !ok {
			blobsByID[id] = &blob{id: id}
		}

		blobsByID[id].addFile(info)
	}

	blobs := make([]*blob, 0, len(blobsByID))
	for _, b := range blobsByID {
		blobs = append(blobs, b)
	}
	slices.SortFunc(blobs, func(a, b *blob) int {
		return cmp.Compare(a.id, b.id)
	})

	return blobs, hasCacheSubdir, nil
}

// blobIDFromFilename returns the ID of the blob a cache filename belongs to, false for a file of no blob.
func (c *cache) blobIDFromFilename(filename string) (string, bool) {
	for _, suffix := range blobSuffixes {
		if id, ok := strings.CutSuffix(filename, suffix); ok && id != "" {
			return id, true
		}
	}

	return "", false
}

// blob is one blob's cache files.
type blob struct {
	// id is the blob ID.
	id string

	// size is the disk space evicting the files frees.
	size uint64
}

// addFile adds a cache file to the blob. Its allocated blocks count, since data
// files are sparse; a file linked elsewhere frees nothing.
func (b *blob) addFile(info os.FileInfo) {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		if stat.Nlink <= 1 {
			b.size += uint64(stat.Blocks) * 512
		}
	} else {
		b.size += uint64(info.Size())
	}
}

// evict acquires an exclusive non-blocking lock on the blob's GC lock file,
// verifies the locked inode is still linked at lockPath, and unlinks every
// cache file of the blob with the GC lock last while its fd is still held.
func (b *blob) evict(dir string) (bool, error) {
	lockPath := filepath.Join(dir, b.id+cacheGCLockSuffix)
	file, err := os.OpenFile(lockPath, os.O_RDWR|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) {
		file, err = os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
		if errors.Is(err, os.ErrExist) {
			return false, nil
		}
	}
	if err != nil {
		return false, err
	}
	defer func() {
		// Closing the lock file descriptor releases the exclusive flock.
		_ = file.Close()
	}()

	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return false, nil
		}

		return false, err
	}

	// Verify the locked inode is still linked at lockPath, guarding against a concurrent unlink.
	lockedInfo, err := file.Stat()
	if err != nil {
		return false, err
	}

	pathInfo, err := os.Lstat(lockPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}

		return false, err
	}

	if !os.SameFile(lockedInfo, pathInfo) {
		return false, nil
	}

	for _, suffix := range blobSuffixes {
		if err := os.Remove(filepath.Join(dir, b.id+suffix)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}

	return true, nil
}
