# Dragonfly Performance Dashboard

Static Vite + React dashboard for visualizing `dfbench` benchmark results published by
`dragonflyoss/dragonfly` CI into Supabase (schema `dfperf`).

## Data source

At build time the dashboard reads two public Vite variables:

| Variable | Purpose |
| --- | --- |
| `VITE_SUPABASE_URL` | Supabase project URL, e.g. `https://gfbnuojwmpkvsellozwq.supabase.co` |
| `VITE_SUPABASE_ANON_KEY` | Public anon / publishable key (read-only via RLS) |

Never place a `service_role` or `sb_secret_` key in this repository or workflow; `vite.config.ts`
rejects non-anon keys at build time. When either variable is unset, local and pull request builds
fall back to local sample data at `public/data/runs.json`, while the Pages workflow fails instead of
deploying sample data.

## Supabase setup

1. Apply [`supabase/schema.sql`](supabase/schema.sql) to the target Supabase project.
2. In Supabase **Project Settings -> Data API -> Exposed schemas**, add `dfperf` (e.g.
   `public, storage, dfperf`).
3. Configure repository secrets:
   - `dragonflyoss/dragonfly`: `SUPABASE_URL`, `SUPABASE_SERVICE_ROLE_KEY` (write path).
   - `dragonflyoss/perf-tests`: `VITE_SUPABASE_URL`, `VITE_SUPABASE_ANON_KEY` (read-only Pages build).
4. In `dragonflyoss/perf-tests` **Settings -> Pages**, set Source to **GitHub Actions**.

## Local development

```shell
cd dashboard
npm install
npm test
npm run dev
```
