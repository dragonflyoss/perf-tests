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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dragonflyoss/perf-tests/pkg/nydus"
	"github.com/dragonflyoss/perf-tests/pkg/util"
	humanize "github.com/dustin/go-humanize"
	"github.com/sirupsen/logrus"
	"golang.org/x/sync/errgroup"
)

const (
	// cacheEvictRetries bounds retries while waiting for nydus-snapshotter's daemon
	// reconciliation (triggered on snapshotter Cleanup or every 1 minute) to stop nydusd
	// and release .gc.lock after benchmark pods and containers are removed.
	cacheEvictRetries = 65

	// cacheEvictRetryInterval is the delay between cache eviction retries when blobs are still locked.
	cacheEvictRetryInterval = time.Second
)

// CleanupSummary reports aggregated cleanup actions performed across target nodes.
type CleanupSummary struct {
	// ImagesRemoved is the total image references removed via crictl rmi.
	ImagesRemoved int

	// CacheEvicted summarizes Nydus local disk blob cache evictions.
	CacheEvicted nydus.CacheEvictSummary

	// PageCacheDropped is true when Linux page cache was dropped.
	PageCacheDropped bool

	// DragonflyPeerCleaned is true when the Dragonfly peer DaemonSet cache was cleared.
	DragonflyPeerCleaned bool

	// DragonflySeedPeerCleaned is true when the Dragonfly seed peer StatefulSet cache was cleared.
	DragonflySeedPeerCleaned bool
}

// Add merges another CleanupSummary into c.
func (c *CleanupSummary) Add(o CleanupSummary) {
	c.ImagesRemoved += o.ImagesRemoved
	c.CacheEvicted.EvictedBlobs += o.CacheEvicted.EvictedBlobs
	c.CacheEvicted.EvictedBytes += o.CacheEvicted.EvictedBytes
	c.CacheEvicted.SkippedBlobs += o.CacheEvicted.SkippedBlobs
	c.PageCacheDropped = c.PageCacheDropped || o.PageCacheDropped
	c.DragonflyPeerCleaned = c.DragonflyPeerCleaned || o.DragonflyPeerCleaned
	c.DragonflySeedPeerCleaned = c.DragonflySeedPeerCleaned || o.DragonflySeedPeerCleaned
}

// Cleanup deletes benchmark pods, removes target images, clears Nydus local disk cache and drops page cache.
func (b *nydusBench) Cleanup(ctx context.Context) error {
	var images []string
	if b.config.WorkloadPath != "" {
		workloads, err := b.loadWorkloads()
		if err != nil {
			return err
		}
		images = workloads.Images()
	}

	if b.config.CleanContainerdImages && len(images) == 0 {
		return errors.New("cleanup with --clean-containerd-images requires --workload-path")
	}

	nodes, err := util.ListReadyNodes(ctx, b.config.NodeSelector)
	if err != nil {
		return err
	}

	if err := util.DeletePods(ctx, b.config.Namespace, podLabelSelector); err != nil {
		return fmt.Errorf("delete benchmark pods: %w", err)
	}

	if err := util.DeletePods(ctx, b.config.Namespace, agentLabelSelector); err != nil {
		return fmt.Errorf("delete agent pods: %w", err)
	}

	var summary CleanupSummary
	if b.config.CleanContainerdImages || b.config.CleanCache || b.config.DropPageCache {
		agentID := b.newID()
		agents, err := b.startNodeAgents(ctx, nodes, agentID, false)
		if err != nil {
			return err
		}
		defer b.stopNodeAgents(context.WithoutCancel(ctx), agentID)

		summary, err = b.cleanupNodes(ctx, agents, images)
		if err != nil {
			return err
		}
	}

	dfSummary, err := b.cleanupDragonfly(ctx)
	if err != nil {
		return err
	}
	summary.Add(dfSummary)

	fmt.Printf("Cleanup on %d node(s) complete: %d images removed, %d cache blobs evicted (%s, %d skipped), page cache dropped=%v, dragonfly peer=%v, seed peer=%v\n",
		len(nodes), summary.ImagesRemoved, summary.CacheEvicted.EvictedBlobs, humanize.IBytes(summary.CacheEvicted.EvictedBytes),
		summary.CacheEvicted.SkippedBlobs, summary.PageCacheDropped, summary.DragonflyPeerCleaned, summary.DragonflySeedPeerCleaned)

	return nil
}

// cleanupDragonfly cleans the configured Dragonfly peer and seed peer caches concurrently.
func (b *nydusBench) cleanupDragonfly(ctx context.Context) (CleanupSummary, error) {
	var summary CleanupSummary
	eg, egCtx := errgroup.WithContext(ctx)
	if b.config.CleanDragonflyPeer {
		eg.Go(func() error {
			peer := util.Workload{Label: b.config.PeerLabel, ConfigMap: b.config.PeerConfigMap}
			if err := util.CleanupPeerWorkload(egCtx, b.config.DragonflyNamespace, peer); err != nil {
				return err
			}

			summary.DragonflyPeerCleaned = true
			return nil
		})
	}

	if b.config.CleanDragonflySeedPeer {
		eg.Go(func() error {
			seed := util.Workload{Label: b.config.SeedPeerLabel, ConfigMap: b.config.SeedPeerConfigMap}
			if err := util.CleanupSeedWorkload(egCtx, b.config.DragonflyNamespace, seed); err != nil {
				return err
			}

			summary.DragonflySeedPeerCleaned = true
			return nil
		})
	}

	if err := eg.Wait(); err != nil {
		return summary, err
	}

	return summary, nil
}

// cleanupNodes cleans all target nodes concurrently.
func (b *nydusBench) cleanupNodes(ctx context.Context, agents []*nodeAgent, images []string) (CleanupSummary, error) {

	summaries := make([]CleanupSummary, len(agents))
	errs := make([]error, len(agents))
	var wg sync.WaitGroup
	for i, a := range agents {
		wg.Go(func() {
			summaries[i], errs[i] = a.cleanup(ctx, images)
		})
	}
	wg.Wait()

	var total CleanupSummary
	for i, err := range errs {
		if err != nil {
			return total, err
		}

		total.Add(summaries[i])
	}

	return total, nil
}

// cleanup runs the configured image, Nydus blob cache and page cache cleanup steps on this node.
func (a *nodeAgent) cleanup(ctx context.Context, images []string) (CleanupSummary, error) {
	var summary CleanupSummary

	if a.config.CleanContainerdImages || a.config.CleanCache {
		if err := a.removeBenchmarkSandboxes(ctx); err != nil {
			return summary, err
		}
	}

	if a.config.CleanContainerdImages && len(images) > 0 {
		removed, err := a.removeImages(ctx, images)
		if err != nil {
			return summary, err
		}

		summary.ImagesRemoved = removed
	}

	if a.config.CleanCache {
		evicted, err := a.evictCache(ctx)
		if err != nil {
			return summary, err
		}

		summary.CacheEvicted = evicted
	}

	if a.config.DropPageCache {
		if err := a.dropPageCache(ctx); err != nil {
			return summary, err
		}

		summary.PageCacheDropped = true
	}

	return summary, nil
}

// removeBenchmarkSandboxes removes any stopped CRI pod sandboxes and containers left
// behind by deleted benchmark pods so their active Nydus snapshots are released before
// image removal and blob cache eviction.
func (a *nodeAgent) removeBenchmarkSandboxes(ctx context.Context) error {
	script := `i=0; for id in $(crictl pods --label "$1" -q); do (crictl rmp -f "$id" >/dev/null 2>&1 || true) & i=$((i + 1)); [ $((i % 16)) -eq 0 ] && wait; done; wait`
	if _, err := a.exec(ctx, "sh", "-c", script, "_", podLabelSelector); err != nil {
		return fmt.Errorf("remove benchmark sandboxes on %s: %w \nmessage: %s", a.nodeName, err, util.Stderr(err))
	}

	return nil
}

// removeImages deletes each target image from containerd on this node via crictl rmi.
func (a *nodeAgent) removeImages(ctx context.Context, images []string) (int, error) {
	removed := 0
	for _, image := range images {
		if _, err := a.exec(ctx, "crictl", "rmi", image); err != nil {
			stderr := util.Stderr(err)
			if strings.Contains(strings.ToLower(stderr), "no such image") {
				continue
			}

			return removed, fmt.Errorf("remove image %s on %s: %w \nmessage: %s", image, a.nodeName, err, stderr)
		}

		removed++
	}

	return removed, nil
}

// evictCache runs evict-cache inside the node agent pod, descending into a cache/
// subdirectory when CacheDir points at the snapshotter root and retrying briefly
// if an exiting nydusd still holds .gc.lock.
func (a *nodeAgent) evictCache(ctx context.Context) (nydus.CacheEvictSummary, error) {
	script := `dir="$1"; if [ -d "$dir/cache" ]; then dir="$dir/cache"; fi; exec dfbench nydus-bench evict-cache --dir "$dir"`

	var total nydus.CacheEvictSummary
	for attempt := range cacheEvictRetries {
		out, err := a.exec(ctx, "sh", "-c", script, "_", a.config.CacheDir)
		if err != nil {
			return total, fmt.Errorf("evict nydus cache on %s: %w \nmessage: %s", a.nodeName, err, util.Stderr(err))
		}

		var pass nydus.CacheEvictSummary
		if err := json.Unmarshal(out, &pass); err != nil {
			return total, fmt.Errorf("decode evict-cache output on %s: %w", a.nodeName, err)
		}

		total.EvictedBlobs += pass.EvictedBlobs
		total.EvictedBytes += pass.EvictedBytes
		total.SkippedBlobs = pass.SkippedBlobs
		if pass.SkippedBlobs == 0 || attempt == cacheEvictRetries-1 {
			break
		}

		if attempt == 0 {
			fmt.Printf("Waiting for nydusd to release %d locked cache blob(s) on %s ...\n", pass.SkippedBlobs, a.nodeName)
		}

		select {
		case <-ctx.Done():
			return total, ctx.Err()
		case <-time.After(cacheEvictRetryInterval):
		}
	}

	if total.SkippedBlobs > 0 {
		logrus.Warnf("%d blob(s) in %s remained locked by active daemons on %s and were skipped", total.SkippedBlobs, a.config.CacheDir, a.nodeName)
	}

	return total, nil
}

// dropPageCache flushes dirty pages and drops the Linux page, dentry and inode caches on this node.
func (a *nodeAgent) dropPageCache(ctx context.Context) error {
	if _, err := a.exec(ctx, "sh", "-c", "sync && echo 3 > /proc/sys/vm/drop_caches"); err != nil {
		return fmt.Errorf("drop page cache on %s: %w \nmessage: %s", a.nodeName, err, util.Stderr(err))
	}

	return nil
}
