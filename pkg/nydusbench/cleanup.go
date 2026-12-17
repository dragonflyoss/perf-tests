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

	"github.com/dragonflyoss/perf-tests/pkg/nydus"
	"github.com/dragonflyoss/perf-tests/pkg/util"
	"github.com/sirupsen/logrus"
)

// CleanupSummary reports aggregated cleanup actions performed across target nodes.
type CleanupSummary struct {
	// ImagesRemoved is the total image references removed via crictl rmi.
	ImagesRemoved int

	// CacheEvicted summarizes Nydus local disk blob cache evictions.
	CacheEvicted nydus.CacheEvictSummary

	// PageCacheDropped is true when Linux page cache was dropped.
	PageCacheDropped bool
}

// Add merges another CleanupSummary into c.
func (c *CleanupSummary) Add(o CleanupSummary) {
	c.ImagesRemoved += o.ImagesRemoved
	c.CacheEvicted.EvictedBlobs += o.CacheEvicted.EvictedBlobs
	c.CacheEvicted.EvictedBytes += o.CacheEvicted.EvictedBytes
	c.CacheEvicted.SkippedBlobs += o.CacheEvicted.SkippedBlobs
	c.PageCacheDropped = c.PageCacheDropped || o.PageCacheDropped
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

	agentID := b.newID()
	agents, err := b.startNodeAgents(ctx, nodes, agentID, false)
	if err != nil {
		return err
	}
	defer b.stopNodeAgents(context.WithoutCancel(ctx), agentID)

	summary, err := b.cleanupNodes(ctx, agents, images)
	if err != nil {
		return err
	}

	fmt.Printf("Cleanup on %d node(s) complete: %d images removed, %d cache blobs evicted (%d skipped), page cache dropped=%v\n",
		len(nodes), summary.ImagesRemoved, summary.CacheEvicted.EvictedBlobs, summary.CacheEvicted.SkippedBlobs, summary.PageCacheDropped)

	return nil
}

// cleanupNodes deletes lingering benchmark pods once, then cleans all target nodes concurrently.
func (b *nydusBench) cleanupNodes(ctx context.Context, agents []*nodeAgent, images []string) (CleanupSummary, error) {
	// Delete any lingering benchmark pods first so containerd releases snapshot references across all nodes.
	if err := util.DeletePods(ctx, b.config.Namespace, podLabelSelector); err != nil {
		return CleanupSummary{}, fmt.Errorf("delete benchmark pods: %w", err)
	}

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

// removeImages deletes each target image from containerd on this node via crictl rmi.
func (a *nodeAgent) removeImages(ctx context.Context, images []string) (int, error) {
	removed := 0
	for _, image := range images {
		script := `set -e
if [ -n "$(crictl images -q "$1")" ]; then
  crictl rmi "$1" >/dev/null
  echo removed
fi`
		out, err := a.exec(ctx, "sh", "-c", script, "_", image)
		if err != nil {
			return removed, fmt.Errorf("remove image %s on %s: %w \nmessage: %s", image, a.nodeName, err, util.Stderr(err))
		}

		if strings.TrimSpace(string(out)) == "removed" {
			removed++
		}
	}

	return removed, nil
}

// evictCache runs evict-cache inside the node agent pod and returns the eviction summary.
func (a *nodeAgent) evictCache(ctx context.Context) (nydus.CacheEvictSummary, error) {
	out, err := a.exec(ctx, "dfbench", "nydus-bench", "evict-cache", "--dir", a.config.CacheDir)
	if err != nil {
		return nydus.CacheEvictSummary{}, fmt.Errorf("evict nydus cache on %s: %w \nmessage: %s", a.nodeName, err, util.Stderr(err))
	}

	var summary nydus.CacheEvictSummary
	if err := json.Unmarshal(out, &summary); err != nil {
		return nydus.CacheEvictSummary{}, fmt.Errorf("decode evict-cache output on %s: %w", a.nodeName, err)
	}

	if summary.SkippedBlobs > 0 {
		logrus.Warnf("%d blob(s) in %s remained locked by active daemons on %s and were skipped", summary.SkippedBlobs, a.config.CacheDir, a.nodeName)
	}

	return summary, nil
}

// dropPageCache flushes dirty pages and drops the Linux page, dentry and inode caches on this node.
func (a *nodeAgent) dropPageCache(ctx context.Context) error {
	if _, err := a.exec(ctx, "sh", "-c", "sync && echo 3 > /proc/sys/vm/drop_caches"); err != nil {
		return fmt.Errorf("drop page cache on %s: %w \nmessage: %s", a.nodeName, err, util.Stderr(err))
	}

	return nil
}
