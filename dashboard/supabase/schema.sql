-- Postgres schema for Dragonfly performance benchmark results (Supabase).
-- Target project: gfbnuojwmpkvsellozwq (https://gfbnuojwmpkvsellozwq.supabase.co)
--
-- Tables, indexes, RLS policies, and grants live in schema `dfperf` (not `public`).
-- After applying this SQL in the Supabase SQL Editor, expose schema `dfperf` under:
--   Project Settings -> Data API -> Exposed schemas (e.g. `public, storage, dfperf`).
--
-- Access model:
--   - `anon`, `authenticated`: USAGE on `dfperf`, SELECT only on rows where `published = true`.
--   - `service_role`: full write access, used only by CI in `dragonflyoss/dragonfly`.

create schema if not exists dfperf;

revoke all on schema dfperf from public;
grant usage on schema dfperf to anon, authenticated, service_role;

create table if not exists dfperf.runs (
  id text primary key,
  repo text not null default 'dragonflyoss/dragonfly',
  ref_name text not null,
  git_sha text not null,
  git_short_sha text not null,
  dragonfly_version text,
  client_version text,
  event_name text not null,
  workflow_run_id bigint,
  workflow_run_url text,
  runner_label text not null,
  runner_os text,
  runner_arch text,
  runner_cpus integer,
  runner_memory_bytes bigint,
  k8s_peers integer,
  k8s_seeds integer,
  cluster_mode text not null default 'kind-with-manager',
  status text not null,
  started_at timestamptz not null,
  finished_at timestamptz not null,
  metadata jsonb not null default '{}'::jsonb,
  published boolean not null default true,
  ingested_at timestamptz not null default now()
);

create index if not exists runs_started_at_idx
  on dfperf.runs (started_at desc);

create index if not exists runs_published_idx
  on dfperf.runs (published) where published = true;

create index if not exists runs_ref_started_idx
  on dfperf.runs (ref_name, started_at desc);

create table if not exists dfperf.cases (
  run_id text not null references dfperf.runs(id) on delete cascade,
  case_key text not null,
  suite text not null,
  target text not null,
  mode text not null default '',
  peers integer,
  concurrency integer,
  status text not null,
  elapsed_sec double precision,
  total_ops integer not null default 0,
  succeeded_ops integer not null default 0,
  failed_ops integer not null default 0,
  failed_pct double precision not null default 0,
  latency_min_ms double precision,
  latency_avg_ms double precision,
  latency_med_ms double precision,
  latency_p90_ms double precision,
  latency_p95_ms double precision,
  latency_p99_ms double precision,
  latency_max_ms double precision,
  traffic_total_bytes bigint,
  traffic_back_to_source_bytes bigint,
  traffic_remote_peer_bytes bigint,
  traffic_local_peer_bytes bigint,
  back_to_source_pct double precision,
  throughput_gbps double precision,
  raw_report text,
  primary key (run_id, case_key)
);

create index if not exists cases_suite_target_idx
  on dfperf.cases (suite, target, mode);

alter table dfperf.runs enable row level security;
alter table dfperf.cases enable row level security;

revoke all on table dfperf.runs from public, anon, authenticated, service_role;
revoke all on table dfperf.cases from public, anon, authenticated, service_role;

grant select on table dfperf.runs to anon, authenticated;
grant select on table dfperf.cases to anon, authenticated;

grant select, insert, update, delete on table dfperf.runs to service_role;
grant select, insert, update, delete on table dfperf.cases to service_role;

drop policy if exists "published runs are readable" on dfperf.runs;
create policy "published runs are readable"
  on dfperf.runs
  for select
  to anon, authenticated
  using (published = true);

drop policy if exists "published cases are readable" on dfperf.cases;
create policy "published cases are readable"
  on dfperf.cases
  for select
  to anon, authenticated
  using (
    exists (
      select 1 from dfperf.runs r
      where r.id = cases.run_id and r.published = true
    )
  );
