# nydus-bench

Benchmark startup latency of Nydus v3 pods spread across Ready nodes matching `--node-selector`. `dfbench` prints pod
lifecycle latencies, containerd pull breakdown (via OpenTelemetry), and `nydus-snapshotter` / `nydusd` metrics.

## Prerequisites

- Nodes running upstream `containerd` and `nydus-snapshotter` v3 (serving `/metrics` on `127.0.0.1:4010`).
- Target nodes labeled `d7y.io/nydus-snapshotter=true` (or pass `--node-selector`).
- Containerd OTLP export enabled on each target node for auth/manifest/config/bootstrap breakdown:

```shell
sudo mkdir -p /etc/systemd/system/containerd.service.d
cat <<'EOF' | sudo tee /etc/systemd/system/containerd.service.d/otel.conf >/dev/null
[Service]
Environment="OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318"
Environment="OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf"
Environment="OTEL_SERVICE_NAME=containerd"
Environment="OTEL_TRACES_SAMPLER=always_on"
EOF
sudo systemctl daemon-reload && sudo systemctl restart containerd
```

To disable it afterwards:

```shell
sudo rm -f /etc/systemd/system/containerd.service.d/otel.conf
sudo systemctl daemon-reload && sudo systemctl restart containerd
```

## Run in Kubernetes

1. Create the namespace, kubeconfig secret, and workload ConfigMap (see `workloads/single.yaml` and
   `workloads/mixed.yaml`):

   ```shell
   kubectl create namespace nydus-bench
   kubectl create configmap nydus-bench-workload -n nydus-bench --from-file=workload.yaml=workloads/single.yaml
   ```

2. Edit `args` in `nydus-bench.yaml` (`--node-selector`, `--replicas`, `--pod-label`, `--image-pull-secret`).

3. For a cold start, run the cleanup Job first, then start the benchmark Job and follow its logs:

   ```shell
   kubectl apply -n nydus-bench -f nydus-bench-cleanup.yaml
   kubectl logs -n nydus-bench -f job/nydus-bench-cleanup
   kubectl apply -n nydus-bench -f nydus-bench.yaml
   kubectl logs -n nydus-bench -f job/nydus-bench
   ```

   The Job is marked `Failed` when more than 1% of pods fail to become ready.

4. Delete the Jobs before the next run, their names are fixed:

   ```shell
   kubectl delete -n nydus-bench job/nydus-bench job/nydus-bench-cleanup
   ```

## Run locally

Install `dfbench`, it uses the current `kubectl` context:

```shell
go install github.com/dragonflyoss/perf-tests/cmd/dfbench@latest
dfbench nydus-bench cleanup -f tools/nydus-bench/workloads/single.yaml
dfbench nydus-bench -f tools/nydus-bench/workloads/single.yaml --replicas 20 --pod-label env=bench
```

Pin a single node with `--node-selector kubernetes.io/hostname=<node>`. For a local disk cache-hit run after a cold
run, drop only the page cache:

```shell
dfbench nydus-bench cleanup --clean-containerd-images=false --clean-cache=false --drop-page-cache=true
dfbench nydus-bench -f tools/nydus-bench/workloads/single.yaml --replicas 20
```

## Knobs

All knobs are flags, set them in the Job `args` or on the command line.

| Flag                          | Default                            | Description                                    |
| ----------------------------- | ---------------------------------- | ---------------------------------------------- |
| `--namespace`                 | `nydus-bench`                      | Namespace for benchmark and node agent pods.   |
| `--node-selector`             | `d7y.io/nydus-snapshotter=true`    | Node selector (`kubectl -l`) for Ready nodes.  |
| `--workload-path`, `-f`       | none                               | Path to the workload YAML file.                |
| `--replicas`                  | `0`                                | Override pod count per entry (`0` uses YAML).  |
| `--keep-pods`                 | `false`                            | Keep benchmark pods after the run finishes.    |
| `--image-pull-secret`         | none                               | Repeatable `imagePullSecret` name.             |
| `--pod-label`                 | none                               | Repeatable `key=value` label for pods.         |
| `--prefetch-wait`             | `30s`                              | Max wait after Ready for prefetch (`0s` off).  |
| `--metrics-port`              | `4010`                             | Localhost port of `nydus-snapshotter` metrics. |
| `--cache-dir`                 | `/var/lib/nydus-snapshotter/cache` | Host Nydus blob cache directory.               |
| `--containerd-socket`         | `/run/containerd/containerd.sock`  | Host containerd CRI socket path.               |
| `--containerd-otel-port`      | `4318`                             | Node agent OTLP/HTTP port (`0` off).           |
| `--agent-image`               | `dragonflyoss/nydus-bench:latest`  | Node agent image (`crictl`, `curl`, dfbench).  |
| `--clean-containerd-images`   | `true`                             | cleanup: remove images via `crictl rmi`.       |
| `--clean-cache`               | `true`                             | cleanup: evict blobs under `.gc.lock`.         |
| `--drop-page-cache`           | `true`                             | cleanup: drop Linux page/dentry/inode caches.  |
| `--clean-dragonfly-peer`      | `false`                            | cleanup: restart Dragonfly peer DaemonSet.     |
| `--clean-dragonfly-seed-peer` | `false`                            | cleanup: restart Dragonfly seed StatefulSet.   |
| `--dragonfly-namespace`       | `dragonfly-system`                 | cleanup: namespace of Dragonfly workloads.     |
| `--peer-label`                | `component=client`                 | cleanup: label selector of peer DaemonSet/CM.  |
| `--peer-configmap`            | none                               | cleanup: peer ConfigMap (default by label).    |
| `--seed-peer-label`           | `component=seed-client`            | cleanup: label selector of seed StatefulSet.   |
| `--seed-peer-configmap`       | none                               | cleanup: seed ConfigMap (default by label).    |
| `--timeout`                   | `30m`                              | Overall benchmark or cleanup timeout.          |
| `--kubeconfig`                | none                               | Kubeconfig path, defaults to `$KUBECONFIG`.    |
| `--log-level`                 | `info`                             | `debug` prints every `kubectl` command.        |

## Reading the report

```text
nydus-bench

  Run                    20 pods on 1 node (worker-1), 1 image(s), 11.6s
  Target                 registry.example.com/bench/nginx:1.27-nydus-v3

  Pods                   20 total, 20 succeeded
  Failed                 0 of 20 (0.00%)

  Pod Stages (ms)             min     avg     med   p(90)   p(95)   p(99)     max
    1. schedule             12.00   24.50   22.00   38.00   44.00   52.00   52.00  (assign pod to node)
    2. pod setup            80.00  120.40  110.00  180.00  210.00  240.00  240.00  (pause, CNI, volumes)
    3. pull queue            0.00 1827.80 1682.00 3380.00 3620.00 3830.00 3830.00  (kubelet pull queue)
    4. image pull          185.00  312.40  298.00  440.00  490.00  520.00  520.00  (token, manifest, config, bootstrap)
    5. container start     142.00  285.10  260.00  410.00  450.00  490.00  490.00  (FUSE, overlayfs, runc)
    6. readiness            90.00  330.30  310.00  520.00  580.00  640.00  640.00  (app ready, HTTP probe)

  Pod Startup (ms)            min     avg     med   p(90)   p(95)   p(99)     max
    container started      420.00 2570.20 2380.00 4390.00 4710.00 5050.00 5050.00  (stages 1-5)
    pod ready              510.00 2900.50 2690.00 4880.00 5210.00 5540.00 5540.00  (stages 1-6)

  Containerd (ms)           count     ok%     min     avg     med   p(90)   p(95)   p(99)     max
    1. token fetch             20 100.00%   28.10   44.20   41.50   62.00   71.00   84.00   84.00
    2. manifest head           20 100.00%   11.20   19.80   18.40   29.00   34.00   41.00   41.00
    3. manifest get            20 100.00%   14.50   26.30   24.10   39.00   45.00   52.00   52.00
    4. config get              20 100.00%    9.80   18.40   17.20   28.00   31.00   37.00   37.00
    5. bootstrap get           20 100.00%   41.00   88.60   82.00  134.00  152.00  176.00  176.00

  Nydus (ms)                count     ok%     avg   p(50)   p(90)   p(95)   p(99)
    1. snapshot prepare        60 100.00%    3.80    2.90    6.80    7.40    7.90  (create snapshot directory)
    2. snapshot commit         20 100.00%    2.10    1.60    3.40    3.80    4.00  (commit image layer)
    3. daemon start            20 100.00%  168.50  155.00  280.00  340.00  390.00  (nydusd + FUSE mount)
    4. snapshot mounts         20 100.00%    6.10    4.80   11.20   13.50   15.10  (FUSE mountpoint)
    5. token fetch             20 100.00%   36.20   31.00   58.00   61.50   63.80  (registry bearer token)
    6. io backend read        412 100.00%   29.60   24.00   56.00   72.00  118.00  (on-demand chunk read)
    7. io fuse read         18420 100.00%    2.10    1.20    4.10    7.80   19.50  (FUSE file data reads)
    8. io fuse operations   29100 100.00%    1.40    0.90    2.80    5.20   14.00  (FUSE read + metadata)

  Nydus Prefetch (ms)       count     ok%     avg   p(50)   p(90)   p(95)   p(99)
    startup                   640 100.00%   45.20   36.00   88.00  112.00  180.00  (until all pods ready)
    total                    2480 100.00%   51.80   42.00  104.00  128.00  224.00  (until prefetch done)

  Prefetch Tasks         48 total, 48 succeeded (100.00%), waited 18.2s
  Backend I/O            186.4 MiB on-demand (http: 186.4 MiB), 1.42 GiB prefetch (http: 1.42 GiB)
  Local Cache            2140 hits (112.0 MiB), 2892 writes (0 failed, 1.55 GiB), 96.80% cached (1.55 GiB / 1.60 GiB)
  Daemons                20 running, 0 unresponsive, 0 unexpected exits
  Metrics                1 of 1 nodes read

  Result                 PASSED, ✓ pod failed rate<0.01
```

| Row              | Meaning                                                                            |
| ---------------- | ---------------------------------------------------------------------------------- |
| `Pod Stages`     | Sequential per-stage latency from schedule and pod setup through readiness probe.  |
| `Pod Startup`    | End-to-end latency from pod creation to container started (1-5) and ready (1-6).   |
| `Containerd`     | Registry bearer auth, manifest `HEAD`/`GET`, config, and bootstrap HTTP from OTel. |
| `Nydus`          | Prometheus histogram deltas from `nydus-snapshotter` `/metrics` ordered by stage.  |
| `Nydus Prefetch` | Background prefetch request latency during startup and across the full run.        |
| `Prefetch Tasks` | Background prefetch task completions and time waited for prefetch to settle.       |
| `Backend I/O`    | On-demand and prefetch bytes fetched from backend, broken down by `source`.        |
| `Local Cache`    | Local blob cache read hits, writes, and live cached coverage across nodes.         |
| `Result`         | `FAILED` and non-zero exit code when more than 1% of pods failed to become ready.  |

## Build the image

```shell
make docker-build-nydus-bench
```

Tag and push it, then update `image` and `--agent-image` in `nydus-bench.yaml` and `nydus-bench-cleanup.yaml`.
