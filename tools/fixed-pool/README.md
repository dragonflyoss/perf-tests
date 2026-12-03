# Fixed-pool benchmark

Run repeatable load against a fixed dataset while varying request size, worker count and rate.
Each action can be called independently:

| `dfbench fixed-pool` action | Inputs | Result |
| --- | --- | --- |
| `data` | Object size B and count N | Object files and a dataset manifest |
| `plan` | Manifest, request size R and worker count W | Plan descriptor and W shards |
| `seed-cache` | Manifest, source URL and Dragonfly proxy | Full reads and integrity checks; logs |
| `worker` | Manifest, plan, source, proxy and load settings | k6 requests and results for one shard |

- Data and plan generation need no HTTP service or Kubernetes.
- Plan generation and Seed preparation both consume the manifest and do not depend on each other.
- Seed preparation is optional; the tester chooses and maintains the cache conditions.

For Kubernetes deployment, see the [deployment guide](deploy/README.md).

## Run natively

Run from the repository root with the Go version in `go.mod`. Workers also need k6 on `PATH`.
Output paths and the small dataset below are examples.

### 1. Generate a dataset and plan

```bash
go build -mod=readonly -o /tmp/dfbench ./cmd/dfbench
/tmp/dfbench fixed-pool data --root ./dataset --size 4194304 --count 2
/tmp/dfbench fixed-pool plan --manifest ./dataset/dataset-manifest.json \
  --range 65536 --workers 1 --out ./plan
```

This creates two 4 MiB objects and 128 regions of 64 KiB for one worker.
To reuse existing outputs, skip their generation and select them directly.

### 2. Arrange the source and optionally prepare the Seed

Serve the generated `dataset/` directory over HTTP so each object is reachable at
`<source-base-url>/objects/sha256/<digest>`. Also provide a reachable Dragonfly HTTP proxy.
These commands do not deploy either service.

```bash
export SOURCE_BASE_URL=http://source.example
export HTTP_PROXY=http://seed.example:4001

# Optional: read the selected objects through Dragonfly before applying load.
/tmp/dfbench fixed-pool seed-cache --manifest ./dataset/dataset-manifest.json \
  --source-base-url "$SOURCE_BASE_URL" --proxy "$HTTP_PROXY"
```

Full GETs check HTTP status, Dragonfly identity headers, body length and SHA-256.
Success does not establish sustained local cache residency or preparation of every backend behind a shared proxy.
Skipping preparation does not ensure a cold cache.

### 3. Run a worker

```bash
export MANIFEST="$PWD/dataset/dataset-manifest.json"
export PLAN="$PWD/plan/request-plan.json"
export RATE=10 DURATION=30s
/tmp/dfbench fixed-pool worker ./tools/fixed-pool/benchmark.js
```

The worker validates its inputs and cycles through its shard using Range GETs. It expects HTTP 206,
permits connection reuse and has no benchmark-level retries or default quality thresholds.
The HTTP transport may replay an idempotent GET on a stale connection.
Workers do not prepare caches or require a preparation record.

For W workers, run W processes with the same manifest, plan and total RATE, setting `WORKER_ID` to
each value from 0 to W-1.
Each process reads only its own shard file; the plan descriptor still describes all shards.
RATE is distributed in proportion to shard sizes, with deterministic rounding that preserves the total.
The tester arranges process placement and start times; duplicate worker IDs are not detected across processes.

## Command and configuration reference

Use `dfbench fixed-pool <action> --help` for command usage and flags.
Worker load settings are supplied through the environment variables listed below.

Integer flags and worker integer environment variables use framework numeric parsing:
`0x10` is 16 and `0100` is 64. Use digits without leading zeros for decimal input.
Size and Range values are raw bytes; unit suffixes such as `MiB` are not supported.

| Action | Required flags | Optional flags and defaults |
| --- | --- | --- |
| `data` | `--root`, `--size`, `--count` | `--generation-workers=1` |
| `plan` | `--manifest`, `--out`, `--range` | `--workers=1` |
| `seed-cache` | `--manifest`, `--source-base-url`, `--proxy` | `--concurrency=1`, `--request-timeout-ms=1800000` |

- Objects have equal size B.
- Plans use `floor(B/R)` complete regions per object; the final `B % R` bytes are excluded.
- Plan output states the included and excluded byte totals.
- Change R or W by generating another plan; the dataset can be reused.

Workers retain their environment-variable interface:

| Variable | Required / default | Meaning |
| --- | --- | --- |
| `MANIFEST` | Required | Dataset manifest path |
| `PLAN` | Required | Plan descriptor path |
| `SOURCE_BASE_URL` | Required | HTTP source base URL |
| `HTTP_PROXY` | Required | Dragonfly HTTP proxy origin |
| `RATE` | Required | Total target requests/s across all W workers |
| `WORKER_ID` | `0` | Local shard index in `0..W-1` |
| `DURATION` | `300s` | Positive duration of at least 1s, in whole milliseconds |
| `TIMEOUT` | `30s` | Per-request timeout |
| `GRACEFUL_STOP` | `TIMEOUT + 5s` | Positive finish allowance, greater than TIMEOUT |
| `PRE_ALLOCATED_VUS` | `64` | Initially allocated VUs |
| `MAX_VUS` | `512` | Maximum VUs, at least PRE_ALLOCATED_VUS |
| `RUN_ID` | Optional | User-defined label; not an enforced unique round identifier |

Request length comes from the plan. If `RANGE` is set, the worker warns that it is ignored.

### dfbench flags and native k6 options

Place dfbench options **before the script**. The script path and everything after it are passed to k6 unchanged:

```bash
/tmp/dfbench fixed-pool worker --log-level=debug --timeout=45s \
  ./tools/fixed-pool/benchmark.js --tag case=baseline
```

`worker --help` shows help for the worker command; `worker benchmark.js --help` invokes k6 help.
Unknown options before the script are rejected by dfbench; options after the script are validated by k6.
Even matching option names after the script belong to k6, not dfbench.

An explicitly supplied positive dfbench `--timeout` limits the complete action, including the worker process.
Omitting it adds no overall deadline to these fixed-pool actions. `TIMEOUT` and `--request-timeout-ms` remain
per-request limits. Log levels affect diagnostics, not stdout reports or machine-readable records.

Native k6 options follow [k6's precedence rules](https://grafana.com/docs/k6/latest/using-k6/k6-options/how-to/).
Use `RATE` and `DURATION` to configure the `fixed_pool` scenario. Native shortcuts such as `--duration` or
`K6_DURATION` can replace this scenario and change the executor. Check `effective_options` in the JSON summary for
the final configuration.

## Reading results

Workers print checked inputs, native k6 progress,
a [shared text report](../proxy-bench/README.md#reading-the-report), and two JSON records:

| Record prefix | Contents |
| --- | --- |
| `PROXY_BENCH_FIXED_POOL_K6_SUMMARY_V1` | Input identities, worker ID, effective options and native k6 summary |
| `PROXY_BENCH_FIXED_POOL_WORKER_EXIT_V1` | Process times, observed k6 exit code and interruption state |

`Consumed` counts plan entries including repeats, not unique regions. Evaluate achieved request rate, failures, dropped
iterations and configured thresholds separately.
`NOT EVALUATED` means no thresholds were configured, not that quality passed.

The dfbench process exits `0` on success and `1` on handled failure. A k6 threshold failure therefore returns dfbench
status `1` while the exit record retains k6's actual status, such as 99. If k6 cannot start, the record contains
`start_error` and omits `exit_code`.
Input rejection before launching k6 produces a diagnostic without a synthetic k6 result. Process success does not prove
the cache state or the tester's quality targets.

## Reusing inputs and changing load

| Change | Required action |
| --- | --- |
| B or N | Generate or select the dataset, then generate its plan |
| R or W | Generate a new plan from the existing manifest |
| RATE, duration or VU settings | Rerun workers with the new settings; reuse the plan |
| Source or proxy | Set the new address; prepare the target only if the experiment requires it |

For multiple workers, preserve the relative shard layout and provide only each worker's own shard locally.
Use distinct WORKER_ID values, the same total RATE and overlapping execution windows. Do not average per-worker P99
values to obtain a global P99.

## Outputs and failure handling

### Output rules

- Use one writer per output location.
- Data/plan directories must be absent, empty, or contain only the empty `objects/sha256/` or
 `shards/` skeleton respectively. Existing files, other directories and symbolic links are rejected.
- Keep the manifest outside the plan output directory.
- Generated bodies are read-only (`0444`).
- Data generation checks available space for `B * N` body bytes without reserving it.

### Failure handling

The manifest or plan descriptor is published last, after all body or shard files have completed.

- Failed data/plan generation may leave partial output. Fix the cause, then explicitly
  **clean failed output or choose a new directory**. Existing outputs are never replaced; there is no automatic resume.
- For failed Seed preparation, fix the reported cause and rerun.
  The command does not clear Dragonfly caches or repair tasks/pieces.

### Using the outputs

- **Copy the manifest unchanged**: its identity is the SHA-256 of the exact file bytes.
- Each worker needs `request-plan.json` and its own shard, but not other workers' shard files.

```text
dataset/                     # Example --root
  dataset-manifest.json
  objects/sha256/<digest>

plan/                        # Example --out
  request-plan.json
  shards/0.json              # 0.json through W-1.json
```
