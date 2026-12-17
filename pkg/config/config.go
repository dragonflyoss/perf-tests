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

	// NydusBench is the configuration for benchmarking Nydus v3 pod startups.
	NydusBench NydusBenchConfig `yaml:"nydus_bench,omitempty" mapstructure:"nydus_bench,omitempty"`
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

// NydusBenchConfig is the configuration for benchmarking Nydus v3 pod startups.
type NydusBenchConfig struct {
	// Namespace is the namespace to run the benchmark and node agent pods in.
	Namespace string `yaml:"namespace,omitempty" mapstructure:"namespace,omitempty"`

	// NodeSelector is the Kubernetes label selector used to select all target Ready nodes.
	NodeSelector string `yaml:"node_selector,omitempty" mapstructure:"node_selector,omitempty"`

	// WorkloadPath is the path to the YAML file defining the Nydus v3 image workloads.
	WorkloadPath string `yaml:"workload_path,omitempty" mapstructure:"workload_path,omitempty"`

	// Replicas overrides the pod count of each workload entry when greater than 0; 0 uses each workload's replicas (default 1).
	Replicas uint32 `yaml:"replicas,omitempty" mapstructure:"replicas,omitempty"`

	// KeepPods keeps benchmark pods after the run finishes for inspection.
	KeepPods bool `yaml:"keep_pods,omitempty" mapstructure:"keep_pods,omitempty"`

	// ImagePullSecrets are the Kubernetes secret names used to pull private images.
	ImagePullSecrets []string `yaml:"image_pull_secrets,omitempty" mapstructure:"image_pull_secrets,omitempty"`

	// PodLabels are extra key=value labels applied to every benchmark pod.
	PodLabels []string `yaml:"pod_labels,omitempty" mapstructure:"pod_labels,omitempty"`

	// PrefetchWait is the maximum duration to wait after all pods are ready for background prefetch to settle, 0 to skip.
	PrefetchWait time.Duration `yaml:"prefetch_wait,omitempty" mapstructure:"prefetch_wait,omitempty"`

	// MetricsPort is the localhost port of nydus-snapshotter /metrics on each node.
	MetricsPort uint32 `yaml:"metrics_port,omitempty" mapstructure:"metrics_port,omitempty"`

	// CacheDir is the host directory holding the shared Nydus v3 blob cache.
	CacheDir string `yaml:"cache_dir,omitempty" mapstructure:"cache_dir,omitempty"`

	// ContainerdSocket is the host containerd CRI socket path.
	ContainerdSocket string `yaml:"containerd_socket,omitempty" mapstructure:"containerd_socket,omitempty"`

	// ContainerdOTelPort is the localhost port on each node agent pod receiving containerd OTLP/HTTP traces, 0 to disable.
	ContainerdOTelPort uint32 `yaml:"containerd_otel_port,omitempty" mapstructure:"containerd_otel_port,omitempty"`

	// AgentImage is the image of the privileged node agent pod (must contain crictl, curl and dfbench).
	AgentImage string `yaml:"agent_image,omitempty" mapstructure:"agent_image,omitempty"`

	// CleanContainerdImages removes target images from containerd via crictl rmi during cleanup.
	CleanContainerdImages bool `yaml:"clean_containerd_images,omitempty" mapstructure:"clean_containerd_images,omitempty"`

	// CleanCache evicts unlocked blobs from CacheDir during cleanup.
	CleanCache bool `yaml:"clean_cache,omitempty" mapstructure:"clean_cache,omitempty"`

	// DropPageCache drops Linux page, dentry and inode caches during cleanup.
	DropPageCache bool `yaml:"drop_page_cache,omitempty" mapstructure:"drop_page_cache,omitempty"`

	// CleanDragonflyPeer disables storage.keep and restarts the Dragonfly peer DaemonSet during cleanup.
	CleanDragonflyPeer bool `yaml:"clean_dragonfly_peer,omitempty" mapstructure:"clean_dragonfly_peer,omitempty"`

	// CleanDragonflySeedPeer disables storage.keep and restarts the Dragonfly seed peer StatefulSet during cleanup.
	CleanDragonflySeedPeer bool `yaml:"clean_dragonfly_seed_peer,omitempty" mapstructure:"clean_dragonfly_seed_peer,omitempty"`

	// DragonflyNamespace is the namespace of the Dragonfly peer and seed peer workloads to cleanup.
	DragonflyNamespace string `yaml:"dragonfly_namespace,omitempty" mapstructure:"dragonfly_namespace,omitempty"`

	// PeerLabel is the label selector of the Dragonfly peer DaemonSet and its ConfigMap when PeerConfigMap is empty.
	PeerLabel string `yaml:"peer_label,omitempty" mapstructure:"peer_label,omitempty"`

	// PeerConfigMap is the name of the dfdaemon ConfigMap of the Dragonfly peers, found by PeerLabel when empty.
	PeerConfigMap string `yaml:"peer_configmap,omitempty" mapstructure:"peer_configmap,omitempty"`

	// SeedPeerLabel is the label selector of the Dragonfly seed peer StatefulSet and its ConfigMap when SeedPeerConfigMap is empty.
	SeedPeerLabel string `yaml:"seed_peer_label,omitempty" mapstructure:"seed_peer_label,omitempty"`

	// SeedPeerConfigMap is the name of the dfdaemon ConfigMap of the Dragonfly seed peers, found by SeedPeerLabel when empty.
	SeedPeerConfigMap string `yaml:"seed_peer_configmap,omitempty" mapstructure:"seed_peer_configmap,omitempty"`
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
		NydusBench: NydusBenchConfig{
			Namespace:              "nydus-bench",
			NodeSelector:           "d7y.io/nydus-snapshotter=true",
			Replicas:               0,
			PrefetchWait:           30 * time.Second,
			MetricsPort:            4010,
			CacheDir:               "/var/lib/nydus-snapshotter/cache",
			ContainerdSocket:       "/run/containerd/containerd.sock",
			ContainerdOTelPort:     4318,
			AgentImage:             "dragonflyoss/nydus-bench:latest",
			CleanContainerdImages:  true,
			CleanCache:             true,
			DropPageCache:          true,
			CleanDragonflyPeer:     false,
			CleanDragonflySeedPeer: false,
			DragonflyNamespace:     "dragonfly-system",
			PeerLabel:              "component=client",
			SeedPeerLabel:          "component=seed-client",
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
