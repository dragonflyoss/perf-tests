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

package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/dragonflyoss/perf-tests/pkg/config"
	"github.com/dragonflyoss/perf-tests/pkg/nydus"
	"github.com/dragonflyoss/perf-tests/pkg/nydusbench"
	"github.com/dragonflyoss/perf-tests/pkg/util"
	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var (
	containerdOTelPort uint32
	evictCacheDir      string
)

// nydusBenchCmd represents the benchmark command for Nydus v3 pod startups.
var nydusBenchCmd = &cobra.Command{
	Use:                "nydus-bench [flags]",
	Short:              "A command line tool for benchmarking Nydus v3 pod startups",
	Args:               cobra.NoArgs,
	DisableAutoGenTag:  true,
	SilenceUsage:       true,
	FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
		defer cancel()

		logrus.Debugf("running nydus benchmark from %s in namespace %s", cfg.NydusBench.WorkloadPath, cfg.NydusBench.Namespace)
		return runNydusBench(ctx, cfg)
	},
}

// init initializes nydus-bench command.
func init() {
	persistentFlags := nydusBenchCmd.PersistentFlags()
	persistentFlags.StringVar(&cfg.NydusBench.Namespace, "namespace", cfg.NydusBench.Namespace, "Specify the namespace to run benchmark and node agent pods in")
	persistentFlags.StringVar(&cfg.NydusBench.NodeSelector, "node-selector", cfg.NydusBench.NodeSelector, "Specify the Kubernetes node label selector (kubectl -l syntax, e.g. kubernetes.io/hostname=<node> for a single node)")
	persistentFlags.StringVarP(&cfg.NydusBench.WorkloadPath, "workload-path", "f", cfg.NydusBench.WorkloadPath, "Specify the path to the YAML file defining Nydus v3 image workloads")
	persistentFlags.Uint32Var(&cfg.NydusBench.MetricsPort, "metrics-port", cfg.NydusBench.MetricsPort, "Specify the localhost metrics port of nydus-snapshotter on each node")
	persistentFlags.StringVar(&cfg.NydusBench.CacheDir, "cache-dir", cfg.NydusBench.CacheDir, "Specify the host blob cache directory of nydus-snapshotter")
	persistentFlags.StringVar(&cfg.NydusBench.ContainerdSocket, "containerd-socket", cfg.NydusBench.ContainerdSocket, "Specify the host containerd CRI socket path")
	persistentFlags.StringVar(&cfg.NydusBench.AgentImage, "agent-image", cfg.NydusBench.AgentImage, "Specify the image of the privileged node agent pod, it must contain crictl, curl and dfbench")

	flags := nydusBenchCmd.Flags()
	flags.Uint32Var(&cfg.NydusBench.Replicas, "replicas", cfg.NydusBench.Replicas, "Override pod count of each workload entry when > 0; 0 uses each entry's replicas (default 1)")
	flags.BoolVar(&cfg.NydusBench.KeepPods, "keep-pods", cfg.NydusBench.KeepPods, "Keep benchmark pods after the run finishes")
	flags.StringSliceVar(&cfg.NydusBench.ImagePullSecrets, "image-pull-secret", cfg.NydusBench.ImagePullSecrets, "Specify Kubernetes imagePullSecret names for private registries")
	flags.StringSliceVar(&cfg.NydusBench.PodLabels, "pod-label", cfg.NydusBench.PodLabels, "Specify extra key=value labels applied to every benchmark pod")
	flags.DurationVar(&cfg.NydusBench.PrefetchWait, "prefetch-wait", cfg.NydusBench.PrefetchWait, "Specify the max duration to wait after all pods are ready for background prefetch to settle, 0 disables waiting")
	flags.Uint32Var(&cfg.NydusBench.ContainerdOTelPort, "containerd-otel-port", cfg.NydusBench.ContainerdOTelPort, "Specify the localhost port on each node agent pod for containerd OTLP/HTTP trace capture, 0 disables OTel capture")

	cleanupFlags := nydusBenchCleanupCmd.Flags()
	cleanupFlags.BoolVar(&cfg.NydusBench.CleanContainerdImages, "clean-containerd-images", cfg.NydusBench.CleanContainerdImages, "Remove target images from containerd via crictl rmi")
	cleanupFlags.BoolVar(&cfg.NydusBench.CleanCache, "clean-cache", cfg.NydusBench.CleanCache, "Evict unlocked blobs from --cache-dir under .gc.lock")
	cleanupFlags.BoolVar(&cfg.NydusBench.DropPageCache, "drop-page-cache", cfg.NydusBench.DropPageCache, "Drop Linux page, dentry and inode caches via /proc/sys/vm/drop_caches")
	cleanupFlags.BoolVar(&cfg.NydusBench.CleanDragonflyPeer, "clean-dragonfly-peer", cfg.NydusBench.CleanDragonflyPeer, "Disable storage.keep and restart the Dragonfly peer DaemonSet to clear its cache")
	cleanupFlags.BoolVar(&cfg.NydusBench.CleanDragonflySeedPeer, "clean-dragonfly-seed-peer", cfg.NydusBench.CleanDragonflySeedPeer, "Disable storage.keep and restart the Dragonfly seed peer StatefulSet to clear its cache")
	cleanupFlags.StringVar(&cfg.NydusBench.DragonflyNamespace, "dragonfly-namespace", cfg.NydusBench.DragonflyNamespace, "Specify the namespace of the Dragonfly peer and seed peer workloads to cleanup")
	cleanupFlags.StringVar(&cfg.NydusBench.PeerLabel, "peer-label", cfg.NydusBench.PeerLabel, "Specify the label selector of the Dragonfly peer DaemonSet and ConfigMap")
	cleanupFlags.StringVar(&cfg.NydusBench.PeerConfigMap, "peer-configmap", cfg.NydusBench.PeerConfigMap, "Specify the dfdaemon ConfigMap name of the Dragonfly peers, default is found by --peer-label")
	cleanupFlags.StringVar(&cfg.NydusBench.SeedPeerLabel, "seed-peer-label", cfg.NydusBench.SeedPeerLabel, "Specify the label selector of the Dragonfly seed peer StatefulSet and ConfigMap")
	cleanupFlags.StringVar(&cfg.NydusBench.SeedPeerConfigMap, "seed-peer-configmap", cfg.NydusBench.SeedPeerConfigMap, "Specify the dfdaemon ConfigMap name of the Dragonfly seed peers, default is found by --seed-peer-label")

	otelFlags := nydusBenchContainerdOTelCollectorCmd.Flags()
	otelFlags.Uint32Var(&containerdOTelPort, "port", 4318, "Localhost port to listen for containerd OTLP/HTTP traces")

	evictFlags := nydusBenchEvictCacheCmd.Flags()
	evictFlags.StringVar(&evictCacheDir, "dir", cfg.NydusBench.CacheDir, "Blob cache directory to evict")

	if err := viper.BindPFlags(persistentFlags); err != nil {
		panic(fmt.Errorf("bind cache nydus-bench persistent flags to viper: %w", err))
	}

	if err := viper.BindPFlags(flags); err != nil {
		panic(fmt.Errorf("bind cache nydus-bench flags to viper: %w", err))
	}

	if err := viper.BindPFlags(cleanupFlags); err != nil {
		panic(fmt.Errorf("bind cache nydus-bench cleanup flags to viper: %w", err))
	}

	nydusBenchCmd.AddCommand(nydusBenchCleanupCmd)
	nydusBenchCmd.AddCommand(nydusBenchContainerdOTelCollectorCmd)
	nydusBenchCmd.AddCommand(nydusBenchEvictCacheCmd)
}

// runNydusBench runs the Nydus v3 pod startup benchmark.
func runNydusBench(ctx context.Context, cfg *config.Config) error {
	stats := nydusbench.NewStats()
	bench := nydusbench.New(&cfg.NydusBench, stats)

	fmt.Printf("Running nydus benchmark from %s ...\n", cfg.NydusBench.WorkloadPath)
	if err := bench.Run(ctx); err != nil {
		logrus.Errorf("failed to run nydus benchmark: %v", err)
		return err
	}

	if err := stats.PrettyPrint(); err != nil {
		logrus.Errorf("failed to print nydus benchmark statistics: %v", err)
		return err
	}

	// Fail the run, and the Job in Kubernetes, when too many pods failed.
	if !stats.GetResult().Pods.Passed() {
		return errors.New("nydus benchmark failed")
	}

	return nil
}

// nydusBenchCleanupCmd represents the cleanup command for the Nydus benchmark.
var nydusBenchCleanupCmd = &cobra.Command{
	Use:                "cleanup [flags]",
	Short:              "Remove benchmark pods, target images, Nydus local disk cache and Linux page cache on target nodes",
	Args:               cobra.NoArgs,
	DisableAutoGenTag:  true,
	SilenceUsage:       true,
	FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
		defer cancel()

		logrus.Debugf("cleaning up nydus benchmark in namespace %s", cfg.NydusBench.Namespace)
		return cleanupNydusBench(ctx, cfg)
	},
}

// cleanupNydusBench cleans up the target nodes so the next run starts cold.
func cleanupNydusBench(ctx context.Context, cfg *config.Config) error {
	stats := nydusbench.NewStats()
	bench := nydusbench.New(&cfg.NydusBench, stats)

	fmt.Printf("Cleaning up nydus benchmark on target nodes in %s ...\n", cfg.NydusBench.Namespace)
	if err := bench.Cleanup(ctx); err != nil {
		logrus.Errorf("failed to cleanup nydus benchmark: %v", err)
		return err
	}

	return nil
}

// nydusBenchContainerdOTelCollectorCmd runs the lightweight OTLP/HTTP trace receiver inside each node agent pod.
var nydusBenchContainerdOTelCollectorCmd = &cobra.Command{
	Use:                "containerd-otel-collector [flags]",
	Short:              "Internal OTLP/HTTP trace receiver for containerd pull breakdown",
	Hidden:             true,
	Args:               cobra.NoArgs,
	DisableAutoGenTag:  true,
	SilenceUsage:       true,
	FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()

		return util.NewContainerdOTelCollector().Serve(ctx, fmt.Sprintf("127.0.0.1:%d", containerdOTelPort))
	},
}

// nydusBenchEvictCacheCmd safely evicts unlocked Nydus blob cache files inside each node agent pod.
var nydusBenchEvictCacheCmd = &cobra.Command{
	Use:                "evict-cache [flags]",
	Short:              "Internal command to safely evict unlocked Nydus blob cache files",
	Hidden:             true,
	Args:               cobra.NoArgs,
	DisableAutoGenTag:  true,
	SilenceUsage:       true,
	FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
	RunE: func(cmd *cobra.Command, args []string) error {
		summary, err := nydus.NewCache(evictCacheDir).Evict()
		if err != nil {
			return err
		}

		return json.NewEncoder(os.Stdout).Encode(summary)
	},
}
