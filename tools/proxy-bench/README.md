# proxy-bench

Load-test the Dragonfly dfdaemon proxy with [k6](https://k6.io). Every request goes through the proxy, the
response body is discarded as it arrives, and k6 prints latency, throughput and error rate at the end.

[run-proxy-bench.sh](run-proxy-bench.sh) reads `MODE` to choose the workload. It invokes k6 or dfbench using
the script paths bundled in the proxy-bench image. Outside that image layout, run the corresponding binary command
directly or provide the expected script paths.

## Prerequisites

- Dragonfly installed in the cluster, see the [root README](../../README.md).
- The test file server: `kubectl apply -f ../file-server/file-server.yaml`.

## Run in Kubernetes

1. Point the Job at the proxy and pick a mode by editing `env` in `proxy-bench.yaml`:

   ```yaml
   - name: HTTP_PROXY
     value: 'http://seed-client:4001'
   - name: MODE
     value: 'repeat' # repeat | random | sequential
   ```

2. Start the Job in the namespace where the proxy and the file server run, the two hostnames above resolve
   there:

   ```shell
   kubectl apply -n dragonfly-system -f proxy-bench.yaml
   ```

3. Follow the logs, the summary is printed when the run ends:

   ```shell
   kubectl logs -n dragonfly-system -f job/proxy-bench
   ```

   The Job is marked `Failed` when more than 1% of the requests failed.

4. Delete the Job before the next run, its name is fixed:

   ```shell
   kubectl delete -n dragonfly-system job/proxy-bench
   ```

## Run locally

Install [k6](https://grafana.com/docs/k6/latest/set-up/install-k6/), then:

```shell
HTTP_PROXY=http://127.0.0.1:4001 k6 run -e MODE=sequential -e RATE=2000 -e MAX_VUS=1024 proxy-bench.js
```

## Modes

| Mode         | What every request does                                                                        |
|--------------|------------------------------------------------------------------------------------------------|
| `repeat`     | Same URL every time, one Dragonfly task, served from the P2P cache.                            |
| `random`     | Unique query string every time, one task per request, always back-to-source.                   |
| `sequential` | Read `FILE_SIZE` bytes head to tail in `CHUNK_SIZE` ranges, cycling through `URL_COUNT` tasks. |

## Knobs

All knobs are environment variables, set them in the Job `env` or with `k6 run -e NAME=value`.

| Name                | Default                    | Description                                              |
|---------------------|----------------------------|----------------------------------------------------------|
| `HTTP_PROXY`        | none                       | Proxy to send requests through.                          |
| `MODE`              | `repeat`                   | `repeat`, `random` or `sequential`.                      |
| `TARGET_URL`        | `http://file-server/4m` \* | Object to download.                                      |
| `RATE`              | `1000`                     | Requests per second.                                     |
| `PRE_ALLOCATED_VUS` | `64`                       | Concurrent requests k6 starts up front.                  |
| `MAX_VUS`           | `512`                      | Max concurrent requests, k6 adds VUs on demand up to it. |
| `DURATION`          | `60s`                      | Test duration.                                           |
| `TIMEOUT`           | `30s`                      | Per-request timeout.                                     |
| `RANGE`             | none                       | Range header for repeat/random, e.g. `0-1023`.           |
| `FILE_SIZE`         | `1073741824` (1GiB)        | sequential: object size in bytes.                        |
| `CHUNK_SIZE`        | `4194304` (4MiB)           | sequential: bytes per request.                           |
| `STREAMS`           | `128`                      | sequential: readers interleaved round-robin.             |
| `URL_COUNT`         | `32`                       | sequential: number of tasks in the pool.                 |
| `SEED_CLIENT_CPUS`  | off                        | CPUs of the seed client, prints `cpu_cost`.              |

\* `http://file-server/1g` in the sequential mode.

## Reading the report

k6 prints a short report instead of its default summary:

```text
proxy-bench (sequential)

  Run           sequential via http://seed-client:4001, 60.0s
  Target        http://file-server/1g
  Load          2000 req/s target, constant-arrival-rate, 64 to 512 VUs
  Sequential    1 GiB in 4 MiB chunks, 256 per pass, 128 streams over 32 URLs

  Requests      119,987 total, 1999.800 req/s, 0 dropped
  Iterations    119,987 complete
  VUs observed  n/a active peak, 261 allocated peak
  Failed        0 of 119,987 (0.00%), status other than 206 or transport error

  Latency (ms)        min      avg      med    p(90)    p(95)    p(99)      max
    request         12.11   127.40   118.62   201.55   233.10   310.27   812.94
    blocked           n/a      n/a      n/a      n/a      n/a      n/a      n/a
    connect          0.00     0.01     0.00     0.00     0.00     0.21     4.10
    sending           n/a      n/a      n/a      n/a      n/a      n/a      n/a
    first byte       0.31     9.85     6.20    18.71    27.02    61.44   402.80
    download        11.02   117.30   111.90   186.02   214.65   281.13   711.50
    iteration         n/a      n/a      n/a      n/a      n/a      n/a      n/a

  Throughput    468.7 GiB received, 67.10 Gbps
  CPU cost      4 cores / 67.10 Gbps = 0.060 core/Gbps

  Result        PASSED, ✓ http_req_failed rate<0.01
```

| Row          | Meaning                                                                              |
|--------------|--------------------------------------------------------------------------------------|
| `Requests`   | HTTP request count and rate, plus iterations that were not started (`dropped_iterations`). |
| `Iterations` | Completed k6 iterations.                                                            |
| `VUs observed` | Sampled active (`vus.max`) and allocated (`vus_max.max`) VU peaks.                 |
| `Failed`     | Wrong status code or transport error, 206 is expected for ranged requests, else 200. |
| `request`    | Whole request, from first byte sent to last byte received.                           |
| `blocked`    | Time waiting before the request can start, including waiting for a connection slot. |
| `connect`    | TCP connect, 0 once connections are reused.                                          |
| `sending`    | Time sending the request.                                                          |
| `first byte` | Wait for the first response byte; includes network and request processing.           |
| `download`   | First to last byte of the response body.                                             |
| `iteration`  | Whole k6 iteration duration.                                                        |
| `Throughput` | Bytes received through the proxy, headers included.                                  |
| `CPU cost`   | Seed client cores per Gbps served, only with `SEED_CLIENT_CPUS`.                     |
| `Result`     | `FAILED` and exit code 99 when a threshold is crossed.                               |

The report reads native k6 metrics through `summary.js`. Missing samples show
`n/a`; an omitted `dropped_iterations` metric shows zero. A run without thresholds
shows `NOT EVALUATED`, rather than a passing verdict. Rendering does not change
the workload, native metrics or threshold evaluation. VU sampling peaks do not
represent exact instantaneous concurrency maxima.

## Build the image

```shell
make docker-build-proxy-bench
```

Tag and push it, then update `image` in `proxy-bench.yaml`.
