// Data types match dashboard/supabase/schema.sql (`dfperf.runs` + `dfperf.cases`).

export interface CaseRow {
  run_id: string;
  case_key: string;
  suite: string;
  target: string;
  mode: string;
  peers: number | null;
  concurrency: number | null;
  status: string;
  elapsed_sec: number | null;
  total_ops: number;
  succeeded_ops: number;
  failed_ops: number;
  failed_pct: number;
  latency_min_ms: number | null;
  latency_avg_ms: number | null;
  latency_med_ms: number | null;
  latency_p90_ms: number | null;
  latency_p95_ms: number | null;
  latency_p99_ms: number | null;
  latency_max_ms: number | null;
  traffic_total_bytes: number | null;
  traffic_back_to_source_bytes: number | null;
  traffic_remote_peer_bytes: number | null;
  traffic_local_peer_bytes: number | null;
  back_to_source_pct: number | null;
  throughput_gbps: number | null;
  raw_report: string | null;
}

export interface RunRow {
  id: string;
  repo: string;
  ref_name: string;
  git_sha: string;
  git_short_sha: string;
  dragonfly_version: string | null;
  client_version: string | null;
  event_name: string;
  workflow_run_id: number | null;
  workflow_run_url: string | null;
  runner_label: string;
  runner_os: string | null;
  runner_arch: string | null;
  runner_cpus: number | null;
  runner_memory_bytes: number | null;
  k8s_peers: number | null;
  k8s_seeds: number | null;
  cluster_mode: string;
  status: string;
  started_at: string;
  finished_at: string;
  metadata?: Record<string, unknown> | null;
  cases: CaseRow[];
}

export const SUPABASE_DB_SCHEMA = "dfperf";

/** Public Supabase URL + anon/publishable key. Not a user login. */
export function supabaseBrowserConfig(): { url: string; key: string } | null {
  const url = (import.meta.env.VITE_SUPABASE_URL ?? "").trim().replace(/\/$/, "");
  const key = (import.meta.env.VITE_SUPABASE_ANON_KEY ?? import.meta.env.VITE_SUPABASE_PUBLISHABLE_KEY ?? "").trim();
  if (url && key) return { url, key };
  return null;
}

export function configuredSource(): "supabase" | "local" {
  return supabaseBrowserConfig() ? "supabase" : "local";
}

let cachedRuns: Promise<RunRow[]> | null = null;

export async function listRuns(limit = 200): Promise<RunRow[]> {
  if (!cachedRuns) {
    cachedRuns = (async () => {
      const cfg = supabaseBrowserConfig();
      if (cfg) {
        const query =
          `/rest/v1/runs?select=id,repo,ref_name,git_sha,git_short_sha,dragonfly_version,client_version,` +
          `event_name,workflow_run_id,workflow_run_url,runner_label,runner_os,runner_arch,runner_cpus,` +
          `runner_memory_bytes,k8s_peers,k8s_seeds,cluster_mode,status,started_at,finished_at,metadata,` +
          `cases(run_id,case_key,suite,target,mode,peers,concurrency,status,elapsed_sec,total_ops,` +
          `succeeded_ops,failed_ops,failed_pct,latency_min_ms,latency_avg_ms,latency_med_ms,` +
          `latency_p90_ms,latency_p95_ms,latency_p99_ms,latency_max_ms,traffic_total_bytes,` +
          `traffic_back_to_source_bytes,traffic_remote_peer_bytes,traffic_local_peer_bytes,` +
          `back_to_source_pct,throughput_gbps,raw_report)` +
          `&published=eq.true&order=started_at.desc&limit=${limit}`;
        const r = await fetch(`${cfg.url}${query}`, {
          cache: "no-cache",
          headers: {
            apikey: cfg.key,
            Authorization: `Bearer ${cfg.key}`,
            Accept: "application/json",
            "Accept-Profile": SUPABASE_DB_SCHEMA,
          },
        });
        if (!r.ok) {
          const text = await r.text().catch(() => "");
          throw new Error(`Supabase HTTP ${r.status}${text ? `: ${text.slice(0, 160)}` : ""}`);
        }
        return (await r.json()) as RunRow[];
      }

      const r = await fetch("./data/runs.json", { cache: "no-cache" });
      if (!r.ok) throw new Error(`data/runs.json: HTTP ${r.status}`);
      return (await r.json()) as RunRow[];
    })().catch((err) => {
      cachedRuns = null;
      throw err;
    });
  }
  return cachedRuns;
}

export const fmtMs = (v: number | null | undefined) =>
  v == null || Number.isNaN(v)
    ? "–"
    : v >= 1000
      ? `${(v / 1000).toFixed(2)}\u00a0s`
      : v >= 100
        ? `${v.toFixed(0)}\u00a0ms`
        : `${v.toFixed(1)}\u00a0ms`;

export const fmtGbps = (v: number | null | undefined) =>
  v == null || Number.isNaN(v) ? "–" : `${v >= 10 ? v.toFixed(1) : v.toFixed(2)}\u00a0Gbps`;

export const fmtPct = (v: number | null | undefined) =>
  v == null || Number.isNaN(v) ? "–" : `${v.toFixed(1)}%`;

export const fmtDate = (s: string) => {
  const d = new Date(s);
  if (Number.isNaN(d.getTime())) return "–";
  return d.toISOString().replace("T", " ").slice(0, 16) + " UTC";
};
