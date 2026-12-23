// Pure aggregation helpers for the dashboard. No DOM, no fetch:
// scripts/test-aggregate.mjs imports this file directly.
import type { CaseRow, RunRow } from "./data";

export const STATS = ["avg", "med", "p90", "p95", "p99", "min", "max"] as const;
export type Stat = (typeof STATS)[number];
export type Metric = "ms" | "gbps";

export interface SeriesDef {
  caseKey: string;
  label: string;
  target: string;
  mode: string;
}

export interface VersionGroup {
  key: string;
  label: string;
  dragonflyVersion: string;
  clientVersion: string;
  gitShortSha: string;
  refs: string[];
  runners: { label: string; runs: number }[];
  first: string;
  latest: string;
  runs: RunRow[];
}

export interface Filter {
  suite?: string;
  ref?: string;
  runner?: string;
}

const SUITE_ORDER = ["file-bench", "dfget-bench", "image-bench", "proxy-bench"];

const SIZE_ORDER: Record<string, number> = {
  "1b": 1,
  "1k": 1e3,
  "1m": 1e6,
  "4m": 4e6,
  "10m": 10e6,
  "100m": 100e6,
  "1g": 1e9,
  "2g": 2e9,
  "4g": 4e9,
  "10g": 10e9,
  "20g": 20e9,
  "30g": 30e9,
};

function targetRank(target: string): number {
  const lower = target.toLowerCase();
  if (lower in SIZE_ORDER) return SIZE_ORDER[lower];
  const m = /(\d+)gb/.exec(lower);
  if (m) return Number(m[1]) * 1e9;
  return Number.MAX_SAFE_INTEGER;
}

export function caseLabel(c: Pick<CaseRow, "target" | "mode">): string {
  return c.mode ? `${c.target} · ${c.mode}` : c.target;
}

export function suitesOf(runs: readonly RunRow[]): string[] {
  const seen = new Set<string>();
  for (const r of runs) {
    for (const c of r.cases ?? []) seen.add(c.suite);
  }
  return [...seen].sort((a, b) => {
    const ia = SUITE_ORDER.indexOf(a);
    const ib = SUITE_ORDER.indexOf(b);
    return (ia < 0 ? SUITE_ORDER.length : ia) - (ib < 0 ? SUITE_ORDER.length : ib) || a.localeCompare(b);
  });
}

export function refsOf(runs: readonly RunRow[]): string[] {
  const counts = new Map<string, number>();
  for (const r of runs) counts.set(r.ref_name, (counts.get(r.ref_name) ?? 0) + 1);
  return [...counts.entries()]
    .sort((a, b) => {
      if (a[0] === "main") return -1;
      if (b[0] === "main") return 1;
      return b[1] - a[1] || a[0].localeCompare(b[0]);
    })
    .map(([ref]) => ref);
}

export function runnersOf(runs: readonly RunRow[]): string[] {
  const counts = new Map<string, number>();
  for (const r of runs) counts.set(r.runner_label, (counts.get(r.runner_label) ?? 0) + 1);
  return [...counts.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).map(([l]) => l);
}

export function seriesOf(runs: readonly RunRow[], suite: string): SeriesDef[] {
  const seen = new Map<string, SeriesDef>();
  for (const r of runs) {
    for (const c of r.cases ?? []) {
      if (c.suite !== suite) continue;
      if (!seen.has(c.case_key)) {
        seen.set(c.case_key, {
          caseKey: c.case_key,
          label: caseLabel(c),
          target: c.target,
          mode: c.mode,
        });
      }
    }
  }
  return [...seen.values()].sort(
    (a, b) => targetRank(a.target) - targetRank(b.target) || a.mode.localeCompare(b.mode) || a.caseKey.localeCompare(b.caseKey),
  );
}

export function shortVersion(r: RunRow): string {
  const df = (r.dragonfly_version ?? "").trim() || r.git_short_sha;
  const cl = (r.client_version ?? "").trim();
  return cl ? `${df} · ${cl}` : df;
}

export function versionKey(r: RunRow): string {
  return `${r.git_sha}|${(r.client_version ?? "").trim()}`;
}

export function groupVersions(runs: readonly RunRow[], filter: Filter = {}): VersionGroup[] {
  const byKey = new Map<string, VersionGroup>();
  for (const r of runs) {
    if (filter.ref && r.ref_name !== filter.ref) continue;
    if (filter.runner && r.runner_label !== filter.runner) continue;
    if (filter.suite && !(r.cases ?? []).some((c) => c.suite === filter.suite)) continue;

    const key = versionKey(r);
    let g = byKey.get(key);
    if (!g) {
      g = {
        key,
        label: shortVersion(r),
        dragonflyVersion: (r.dragonfly_version ?? "").trim() || r.git_short_sha,
        clientVersion: (r.client_version ?? "").trim(),
        gitShortSha: r.git_short_sha,
        refs: [],
        runners: [],
        first: r.started_at,
        latest: r.started_at,
        runs: [],
      };
      byKey.set(key, g);
    }
    g.runs.push(r);
    if (r.started_at < g.first) g.first = r.started_at;
    if (r.started_at >= g.latest) g.latest = r.started_at;
  }

  const out = [...byKey.values()].sort((a, b) => a.first.localeCompare(b.first) || a.key.localeCompare(b.key));
  for (const g of out) {
    g.runs.sort((a, b) => a.started_at.localeCompare(b.started_at));
    const refSet = new Set<string>();
    const runnerMap = new Map<string, number>();
    for (const r of g.runs) {
      refSet.add(r.ref_name);
      runnerMap.set(r.runner_label, (runnerMap.get(r.runner_label) ?? 0) + 1);
    }
    g.refs = [...refSet];
    g.runners = [...runnerMap.entries()]
      .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
      .map(([label, count]) => ({ label, runs: count }));
  }
  return out;
}

export function caseMetricValue(c: CaseRow, metric: Metric, stat: Stat): number | null {
  if (metric === "gbps") return c.throughput_gbps;
  switch (stat) {
    case "min":
      return c.latency_min_ms;
    case "avg":
      return c.latency_avg_ms;
    case "med":
      return c.latency_med_ms;
    case "p90":
      return c.latency_p90_ms;
    case "p95":
      return c.latency_p95_ms;
    case "p99":
      return c.latency_p99_ms;
    case "max":
      return c.latency_max_ms;
  }
}

export interface CellAgg {
  value: number | null;
  btsPct: number | null;
  failedPct: number | null;
  runs: number;
}

/**
 * Average metric across runs in a version group for one caseKey. Only PASS cases
 * feed the metric and back-to-source averages; failedPct covers every case.
 */
export function aggregateCell(runs: readonly RunRow[], caseKey: string, metric: Metric, stat: Stat): CellAgg {
  const vals: number[] = [];
  const bts: number[] = [];
  const fails: number[] = [];
  for (const r of runs) {
    const c = (r.cases ?? []).find((x) => x.case_key === caseKey);
    if (!c) continue;
    if (c.failed_pct != null && Number.isFinite(c.failed_pct)) fails.push(c.failed_pct);
    if (c.status !== "PASS") continue;
    const v = caseMetricValue(c, metric, stat);
    if (v != null && Number.isFinite(v)) vals.push(v);
    if (c.back_to_source_pct != null && Number.isFinite(c.back_to_source_pct)) bts.push(c.back_to_source_pct);
  }
  const mean = (arr: number[]) => (arr.length ? arr.reduce((s, x) => s + x, 0) / arr.length : null);
  return {
    value: mean(vals),
    btsPct: mean(bts),
    failedPct: mean(fails),
    runs: vals.length,
  };
}
