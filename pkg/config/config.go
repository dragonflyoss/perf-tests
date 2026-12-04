/*
 *     Copyright 2024 The Dragonfly Authors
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

package config

import (
	"errors"
	"time"
)

const (
	// DownloaderDfget is the dfget downloader.
	DownloaderDfget = "dfget"

	// DownloaderProxy is the proxy downloader.
	DownloaderProxy = "proxy"
)

// Config is the root configuration for dfbench.
type Config struct {
	// KubeConfig is the path to the kubeconfig file.
	KubeConfig string `yaml:"kubeconfig,omitempty" mapstructure:"kubeconfig,omitempty"`

	// Timeout specifies the timeout for benchmarking
	Timeout time.Duration `yaml:"timeout,omitempty" mapstructure:"timeout,omitempty"`

	// LogLevel is the level with to log for this config
	LogLevel string `yaml:"log_level,omitempty" mapstructure:"log_level,omitempty"`

	// Dragonfly is the configuration for benchmarking dragonfly.
	Dragonfly DragonflyConfig `yaml:"dragonfly,omitempty" mapstructure:"dragonfly,omitempty"`

	// Nydus is the configuration for benchmarking nydus.
	Nydus NydusConfig `yaml:"nydus,omitempty" mapstructure:"nydus,omitempty"`

	// FileBench is the configuration for benchmarking concurrent file downloads.
	FileBench FileBenchConfig `yaml:"file_bench,omitempty" mapstructure:"file_bench,omitempty"`

	// ImageBench is the configuration for benchmarking concurrent image pulls.
	ImageBench ImageBenchConfig `yaml:"image_bench,omitempty" mapstructure:"image_bench,omitempty"`

	// DfgetBench is the configuration for benchmarking concurrent dfget downloads on one peer.
	DfgetBench DfgetBenchConfig `yaml:"dfget_bench,omitempty" mapstructure:"dfget_bench,omitempty"`

	// FixedPool is the configuration for fixed-pool benchmarks.
	FixedPool FixedPoolConfig `yaml:"fixed_pool,omitempty" mapstructure:"fixed_pool,omitempty"`
}

// FixedPoolConfig is the configuration for fixed-pool benchmarks.
type FixedPoolConfig struct {
	// Data is the configuration for dataset generation.
	Data FixedPoolDataConfig `yaml:"data,omitempty" mapstructure:"data,omitempty"`

	// Plan is the configuration for access-plan generation.
	Plan FixedPoolPlanConfig `yaml:"plan,omitempty" mapstructure:"plan,omitempty"`

	// SeedCache is the configuration for independent Seed cache preparation.
	SeedCache FixedPoolSeedCacheConfig `yaml:"seed_cache,omitempty" mapstructure:"seed_cache,omitempty"`

	// Worker is the environment configuration for a k6 worker.
	Worker FixedPoolWorkerConfig `yaml:"worker,omitempty" mapstructure:"worker,omitempty"`
}

// FixedPoolDataConfig is the configuration for deterministic dataset generation.
type FixedPoolDataConfig struct {
	// Root is the output directory for the dataset.
	Root string `yaml:"root,omitempty" mapstructure:"root,omitempty"`

	// Size is the size of each object in bytes.
	Size uint64 `yaml:"size,omitempty" mapstructure:"size,omitempty"`

	// Count is the number of objects to generate.
	Count uint64 `yaml:"count,omitempty" mapstructure:"count,omitempty"`

	// GenerationWorkers is the maximum number of concurrent object generators.
	GenerationWorkers uint64 `yaml:"generation_workers,omitempty" mapstructure:"generation_workers,omitempty"`
}

// FixedPoolPlanConfig is the configuration for reusable access-plan generation.
type FixedPoolPlanConfig struct {
	// ManifestPath is the path to the input dataset manifest.
	ManifestPath string `yaml:"manifest_path,omitempty" mapstructure:"manifest_path,omitempty"`

	// Directory is the plan output directory.
	Directory string `yaml:"directory,omitempty" mapstructure:"directory,omitempty"`

	// RangeBytes is the number of bytes in each request.
	RangeBytes uint64 `yaml:"range_bytes,omitempty" mapstructure:"range_bytes,omitempty"`

	// Workers is the number of load-generator shards.
	Workers uint64 `yaml:"workers,omitempty" mapstructure:"workers,omitempty"`
}

// FixedPoolSeedCacheConfig is the configuration for preparing objects through a proxy.
type FixedPoolSeedCacheConfig struct {
	// Manifest is the path to the input dataset manifest.
	Manifest string `yaml:"manifest,omitempty" mapstructure:"manifest,omitempty"`

	// SourceBaseURL is the HTTP base URL serving the objects.
	SourceBaseURL string `yaml:"source_base_url,omitempty" mapstructure:"source_base_url,omitempty"`

	// Proxy is the Dragonfly HTTP proxy origin.
	Proxy string `yaml:"proxy,omitempty" mapstructure:"proxy,omitempty"`

	// Concurrency is the maximum number of concurrent object requests.
	Concurrency uint64 `yaml:"concurrency,omitempty" mapstructure:"concurrency,omitempty"`

	// RequestTimeoutMS is the full GET timeout in milliseconds.
	RequestTimeoutMS uint64 `yaml:"request_timeout_ms,omitempty" mapstructure:"request_timeout_ms,omitempty"`
}

// FixedPoolWorkerConfig is the input configuration for a fixed-pool worker.
type FixedPoolWorkerConfig struct {
	// Manifest is the path to the input dataset manifest.
	Manifest string `yaml:"manifest,omitempty" mapstructure:"manifest,omitempty"`

	// Plan is the path to the plan descriptor.
	Plan string `yaml:"plan,omitempty" mapstructure:"plan,omitempty"`

	// SourceBaseURL is the HTTP base URL serving the objects.
	SourceBaseURL string `yaml:"source_base_url,omitempty" mapstructure:"source_base_url,omitempty"`

	// Proxy is the Dragonfly HTTP proxy origin.
	Proxy string `yaml:"http_proxy,omitempty" mapstructure:"http_proxy,omitempty"`

	// RunID is an optional user-defined run label.
	RunID string `yaml:"run_id,omitempty" mapstructure:"run_id,omitempty"`

	// WorkerID is the local shard index.
	WorkerID uint64 `yaml:"worker_id,omitempty" mapstructure:"worker_id,omitempty"`

	// Rate is the total target request rate across all workers.
	Rate uint64 `yaml:"rate,omitempty" mapstructure:"rate,omitempty"`

	// PreAllocatedVUs is the initial number of k6 virtual users.
	PreAllocatedVUs uint64 `yaml:"pre_allocated_vus,omitempty" mapstructure:"pre_allocated_vus,omitempty"`

	// MaxVUs is the maximum number of k6 virtual users.
	MaxVUs uint64 `yaml:"max_vus,omitempty" mapstructure:"max_vus,omitempty"`

	// Duration is the planned load duration.
	Duration time.Duration `yaml:"duration,omitempty" mapstructure:"duration,omitempty"`

	// Timeout is the per-request timeout.
	Timeout time.Duration `yaml:"timeout,omitempty" mapstructure:"timeout,omitempty"`

	// GracefulStop is the finish allowance; omitted input derives from Timeout.
	GracefulStop time.Duration `yaml:"graceful_stop,omitempty" mapstructure:"graceful_stop,omitempty"`
}

// DragonflyConfig is the configuration for benchmarking dragonfly.
type DragonflyConfig struct {
	// Namespace is the namespace to use for the benchmark.
	Namespace string `yaml:"namespace,omitempty" mapstructure:"namespace,omitempty"`

	// Number is the number of times to run the benchmark.
	Number uint32 `yaml:"number,omitempty" mapstructure:"number,omitempty"`

	// Downloader is the downloader to use for the benchmark [dfget, proxy], default is dfget.
	Downloader string `yaml:"downloader,omitempty" mapstructure:"downloader,omitempty"`

	// FileSizeLevel is the file size level to use for the benchmark [1b, 1k, 1m, 10m, 1g, 10g, 30g], default is "" to run all levels.
	FileSizeLevel string `yaml:"file_size_level,omitempty" mapstructure:"file_size_level,omitempty"`
}

// NydusConfig is the configuration for benchmarking nydus.
type NydusConfig struct {
	// Namespace is the namespace to use for the benchmark.
	Namespace string `yaml:"namespace,omitempty" mapstructure:"namespace,omitempty"`

	// Number is the number of times to run the benchmark.
	Number uint32 `yaml:"number,omitempty" mapstructure:"number,omitempty"`
}

// FileBenchConfig is the configuration for benchmarking concurrent file downloads.
type FileBenchConfig struct {
	// Namespace is the namespace to use for the benchmark.
	Namespace string `yaml:"namespace,omitempty" mapstructure:"namespace,omitempty"`

	// PeerLabel is the label selector of the peer pods.
	PeerLabel string `yaml:"peer_label,omitempty" mapstructure:"peer_label,omitempty"`

	// SeedPeerLabel is the label selector of the seed peer pods.
	SeedPeerLabel string `yaml:"seed_peer_label,omitempty" mapstructure:"seed_peer_label,omitempty"`

	// PeerContainer is the dfdaemon container name of the peer pods.
	PeerContainer string `yaml:"peer_container,omitempty" mapstructure:"peer_container,omitempty"`

	// SeedPeerContainer is the dfdaemon container name of the seed peer pods.
	SeedPeerContainer string `yaml:"seed_peer_container,omitempty" mapstructure:"seed_peer_container,omitempty"`

	// PeerConfigMap is the name of the dfdaemon ConfigMap of the peers, found by PeerLabel when empty.
	PeerConfigMap string `yaml:"peer_configmap,omitempty" mapstructure:"peer_configmap,omitempty"`

	// SeedPeerConfigMap is the name of the dfdaemon ConfigMap of the seed peers, found by SeedPeerLabel when empty.
	SeedPeerConfigMap string `yaml:"seed_peer_configmap,omitempty" mapstructure:"seed_peer_configmap,omitempty"`

	// Peers is the number of peers to download on, 0 means all peers.
	Peers uint32 `yaml:"peers,omitempty" mapstructure:"peers,omitempty"`

	// File is the file server path to download.
	File string `yaml:"file,omitempty" mapstructure:"file,omitempty"`

	// FileServer is the base URL of the file server, http://file-server.<namespace>.svc when empty.
	FileServer string `yaml:"file_server,omitempty" mapstructure:"file_server,omitempty"`

	// OutputDir is the directory in the peer pods to write the downloaded files to.
	OutputDir string `yaml:"output_dir,omitempty" mapstructure:"output_dir,omitempty"`

	// MetricsPort is the metrics port of the dfdaemon to collect the traffic from.
	MetricsPort uint32 `yaml:"metrics_port,omitempty" mapstructure:"metrics_port,omitempty"`
}

// ImageBenchConfig is the configuration for benchmarking concurrent image pulls.
type ImageBenchConfig struct {
	// Namespace is the namespace to use for the benchmark.
	Namespace string `yaml:"namespace,omitempty" mapstructure:"namespace,omitempty"`

	// PeerLabel is the label selector of the peer pods.
	PeerLabel string `yaml:"peer_label,omitempty" mapstructure:"peer_label,omitempty"`

	// SeedPeerLabel is the label selector of the seed peer pods.
	SeedPeerLabel string `yaml:"seed_peer_label,omitempty" mapstructure:"seed_peer_label,omitempty"`

	// PeerContainer is the dfdaemon container name of the peer pods.
	PeerContainer string `yaml:"peer_container,omitempty" mapstructure:"peer_container,omitempty"`

	// SeedPeerContainer is the dfdaemon container name of the seed peer pods.
	SeedPeerContainer string `yaml:"seed_peer_container,omitempty" mapstructure:"seed_peer_container,omitempty"`

	// PeerConfigMap is the name of the dfdaemon ConfigMap of the peers, found by PeerLabel when empty.
	PeerConfigMap string `yaml:"peer_configmap,omitempty" mapstructure:"peer_configmap,omitempty"`

	// SeedPeerConfigMap is the name of the dfdaemon ConfigMap of the seed peers, found by SeedPeerLabel when empty.
	SeedPeerConfigMap string `yaml:"seed_peer_configmap,omitempty" mapstructure:"seed_peer_configmap,omitempty"`

	// Peers is the number of peer nodes to pull on, 0 means all peer nodes.
	Peers uint32 `yaml:"peers,omitempty" mapstructure:"peers,omitempty"`

	// Image is the image to pull.
	Image string `yaml:"image,omitempty" mapstructure:"image,omitempty"`

	// MetricsPort is the metrics port of the dfdaemon to collect the traffic from.
	MetricsPort uint32 `yaml:"metrics_port,omitempty" mapstructure:"metrics_port,omitempty"`

	// CleanupImage is the image of the cleanup pods, it must contain crictl.
	CleanupImage string `yaml:"cleanup_image,omitempty" mapstructure:"cleanup_image,omitempty"`

	// ContainerdSocket is the containerd socket path on the peer nodes.
	ContainerdSocket string `yaml:"containerd_socket,omitempty" mapstructure:"containerd_socket,omitempty"`
}

// DfgetBenchConfig is the configuration for benchmarking concurrent dfget downloads on one peer.
type DfgetBenchConfig struct {
	// Namespace is the namespace to use for the benchmark.
	Namespace string `yaml:"namespace,omitempty" mapstructure:"namespace,omitempty"`

	// PeerLabel is the label selector of the peer pods, the first one sorted by name is used when Pod is empty.
	PeerLabel string `yaml:"peer_label,omitempty" mapstructure:"peer_label,omitempty"`

	// SeedPeerLabel is the label selector of the seed peer pods, cleaned up along with the peers.
	SeedPeerLabel string `yaml:"seed_peer_label,omitempty" mapstructure:"seed_peer_label,omitempty"`

	// PeerContainer is the dfdaemon container name of the peer pod.
	PeerContainer string `yaml:"peer_container,omitempty" mapstructure:"peer_container,omitempty"`

	// PeerConfigMap is the name of the dfdaemon ConfigMap of the peers, found by PeerLabel when empty.
	PeerConfigMap string `yaml:"peer_configmap,omitempty" mapstructure:"peer_configmap,omitempty"`

	// SeedPeerConfigMap is the name of the dfdaemon ConfigMap of the seed peers, found by SeedPeerLabel when empty.
	SeedPeerConfigMap string `yaml:"seed_peer_configmap,omitempty" mapstructure:"seed_peer_configmap,omitempty"`

	// Pod is the name of the peer pod to download on, found by PeerLabel when empty.
	Pod string `yaml:"pod,omitempty" mapstructure:"pod,omitempty"`

	// Concurrency is the number of dfget to start at once on the peer.
	Concurrency uint32 `yaml:"concurrency,omitempty" mapstructure:"concurrency,omitempty"`

	// Mode is repeat, every dfget downloads the same task, random, every dfget downloads its own task,
	// or fixed, the i-th dfget downloads the task r=<i> on every run.
	Mode string `yaml:"mode,omitempty" mapstructure:"mode,omitempty"`

	// File is the file server path to download.
	File string `yaml:"file,omitempty" mapstructure:"file,omitempty"`

	// FileServer is the base URL of the file server, http://file-server.<namespace>.svc when empty.
	FileServer string `yaml:"file_server,omitempty" mapstructure:"file_server,omitempty"`

	// OutputDir is the directory in the peer pod to write the downloaded files to.
	OutputDir string `yaml:"output_dir,omitempty" mapstructure:"output_dir,omitempty"`

	// MetricsPort is the metrics port of the dfdaemon to collect the traffic from.
	MetricsPort uint32 `yaml:"metrics_port,omitempty" mapstructure:"metrics_port,omitempty"`
}

// New bench configuration.
func New() *Config {
	return &Config{
		KubeConfig: "",
		Timeout:    30 * time.Minute,
		LogLevel:   "info",
		Dragonfly: DragonflyConfig{
			Number:        1,
			Namespace:     "dragonfly-system",
			Downloader:    DownloaderDfget,
			FileSizeLevel: "",
		},
		Nydus: NydusConfig{
			Number:    1,
			Namespace: "nydus-snapshotter",
		},
		FileBench: FileBenchConfig{
			Namespace:         "dragonfly-system",
			PeerLabel:         "component=client",
			SeedPeerLabel:     "component=seed-client",
			PeerContainer:     "client",
			SeedPeerContainer: "seed-client",
			Peers:             0,
			File:              "1g",
			OutputDir:         "/tmp",
			MetricsPort:       4002,
		},
		ImageBench: ImageBenchConfig{
			Namespace:         "dragonfly-system",
			PeerLabel:         "component=client",
			SeedPeerLabel:     "component=seed-client",
			PeerContainer:     "client",
			SeedPeerContainer: "seed-client",
			Peers:             0,
			Image:             "dragonflyoss/image-bench:v1-1gb-4",
			MetricsPort:       4002,
			CleanupImage:      "dragonflyoss/image-bench:latest",
			ContainerdSocket:  "/run/containerd/containerd.sock",
		},
		DfgetBench: DfgetBenchConfig{
			Namespace:     "dragonfly-system",
			PeerLabel:     "component=client",
			SeedPeerLabel: "component=seed-client",
			PeerContainer: "client",
			Concurrency:   10,
			Mode:          "repeat",
			File:          "1g",
			OutputDir:     "/tmp",
			MetricsPort:   4002,
		},
		FixedPool: FixedPoolConfig{
			Data: FixedPoolDataConfig{
				GenerationWorkers: 1,
			},
			Plan: FixedPoolPlanConfig{
				Workers: 1,
			},
			SeedCache: FixedPoolSeedCacheConfig{
				Concurrency:      1,
				RequestTimeoutMS: 1800000,
			},
			Worker: FixedPoolWorkerConfig{
				WorkerID:        0,
				PreAllocatedVUs: 64,
				MaxVUs:          512,
				Duration:        300 * time.Second,
				Timeout:         30 * time.Second,
			},
		},
	}
}

// Validate the configuration.
func (c *Config) Validate() error {
	if c.Timeout <= 1*time.Minute {
		return errors.New("timeout must be greater than 1 minute")
	}

	return nil
}
