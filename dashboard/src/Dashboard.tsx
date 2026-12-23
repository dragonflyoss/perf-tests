import { Fragment, useEffect, useMemo, useState, type ReactNode } from "react";
import {
  aggregateCell,
  groupVersions,
  refsOf,
  runnersOf,
  seriesOf,
  STATS,
  suitesOf,
  type Metric,
  type Stat,
} from "./aggregate";
import { LineChart, logDomain, type Point } from "./Chart";
import { configuredSource, fmtDate, fmtGbps, fmtMs, fmtPct, listRuns, type RunRow } from "./data";
import { usePrefs, type Lang, type Theme } from "./prefs";
import { Verdict } from "./ui";

type Loaded = { state: "loading" } | { state: "error"; error: string } | { state: "ready"; runs: RunRow[] };

function useResults(): Loaded {
  const [st, setSt] = useState<Loaded>({ state: "loading" });
  useEffect(() => {
    let live = true;
    listRuns()
      .then(
        (runs) => live && setSt({ state: "ready", runs }),
        (e: Error) => live && setSt({ state: "error", error: e.message }),
      );
    return () => {
      live = false;
    };
  }, []);
  return st;
}

const fmtAxisMs = (v: number) => (v >= 1000 ? `${+(v / 1000).toFixed(1)}s` : `${+v.toFixed(1)}ms`);
const fmtAxisGbps = (v: number) => `${+v.toFixed(v >= 10 ? 0 : 2)}`;

function Select<T extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: T;
  options: { value: T; label: string }[];
  onChange: (v: T) => void;
}) {
  return (
    <label className="filter">
      <span className="filter-label">{label}</span>
      <span className="filter-box">
        <select value={value} onChange={(e) => onChange(e.target.value as T)}>
          {options.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>
        <svg viewBox="0 0 10 10" aria-hidden="true">
          <path d="M2 3.5 5 6.5 8 3.5" fill="none" stroke="currentColor" strokeWidth="1.2" />
        </svg>
      </span>
    </label>
  );
}

function Delta({ v, base, metric }: { v: number | null; base: number | null; metric: Metric }) {
  if (v == null || base == null || base === 0) return null;
  const pct = ((v - base) / base) * 100;
  if (Math.abs(pct) < 0.05) return null;
  const worse = metric === "ms" ? pct > 0 : pct < 0;
  return <span className={`delta${worse ? " worse" : ""}`}>{`${pct > 0 ? "+" : "−"}${Math.abs(pct).toFixed(1)}%`}</span>;
}

function Segmented<T extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: T;
  options: { value: T; label: ReactNode; title: string }[];
  onChange: (v: T) => void;
}) {
  return (
    <div className="seg" role="group" aria-label={label}>
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          aria-pressed={o.value === value}
          aria-label={o.title}
          title={o.title}
          onClick={() => onChange(o.value)}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

const SUN = (
  <svg viewBox="0 0 12 12" aria-hidden="true">
    <rect x="4" y="4" width="4" height="4" fill="currentColor" />
    <path
      d="M6 0.5v1.5M6 10v1.5M0.5 6H2M10 6h1.5M2.1 2.1l1 1M8.9 8.9l1 1M2.1 9.9l1-1M8.9 3.1l1-1"
      stroke="currentColor"
      strokeWidth="1"
    />
  </svg>
);
const MOON = (
  <svg viewBox="0 0 12 12" aria-hidden="true">
    <path d="M8.5 1.5A4.5 4.5 0 1 0 10.5 8 3.6 3.6 0 0 1 8.5 1.5Z" fill="none" stroke="currentColor" strokeWidth="1" />
  </svg>
);

function PrefControls() {
  const { t, theme, setTheme, lang, setLang } = usePrefs();
  return (
    <div className="prefs">
      <Segmented<Lang>
        label={t.language}
        value={lang}
        onChange={setLang}
        options={[
          { value: "en", label: "EN", title: "English" },
          { value: "zh", label: "中", title: "中文" },
        ]}
      />
      <Segmented<Theme>
        label={t.theme}
        value={theme}
        onChange={setTheme}
        options={[
          { value: "light", label: SUN, title: t.light },
          { value: "dark", label: MOON, title: t.dark },
        ]}
      />
    </div>
  );
}

const ALL = "";
const DEFAULT_REF = "main";

export default function Dashboard() {
  const res = useResults();
  const { t } = usePrefs();
  const [suite, setSuite] = useState<string>("");
  const [metric, setMetric] = useState<Metric>("ms");
  const [stat, setStat] = useState<Stat>("avg");
  // null until the user picks a branch, so the default can follow the loaded refs.
  const [refChoice, setRefFilter] = useState<string | null>(null);
  const [runnerFilter, setRunnerFilter] = useState<string>(ALL);
  const [openKey, setOpenKey] = useState<string | null>(null);
  const [openReportId, setOpenReportId] = useState<string | null>(null);

  const runs = res.state === "ready" ? res.runs : [];
  const suites = useMemo(() => suitesOf(runs), [runs]);
  const refs = useMemo(() => refsOf(runs), [runs]);
  const runners = useMemo(() => runnersOf(runs), [runs]);
  // Default to main so trends never mix branches unless asked to.
  const refFilter = refChoice ?? (refs.includes(DEFAULT_REF) ? DEFAULT_REF : ALL);

  const activeSuite = suite && suites.includes(suite) ? suite : (suites[0] ?? "");
  const series = useMemo(() => (activeSuite ? seriesOf(runs, activeSuite) : []), [runs, activeSuite]);

  const groups = useMemo(
    () =>
      groupVersions(runs, {
        suite: activeSuite || undefined,
        ref: refFilter || undefined,
        runner: runnerFilter || undefined,
      }),
    [runs, activeSuite, refFilter, runnerFilter],
  );

  const matrix = useMemo(
    () => groups.map((g) => series.map((s) => aggregateCell(g.runs, s.caseKey, metric, stat))),
    [groups, series, metric, stat],
  );

  const points: Point[] = useMemo(() => {
    const out: Point[] = [];
    groups.forEach((_g, cat) => {
      series.forEach((s, si) => {
        const c = matrix[cat][si];
        out.push({ cat, caseKey: s.caseKey, value: c.value, btsPct: c.btsPct, runs: c.runs });
      });
    });
    return out;
  }, [groups, series, matrix]);

  const domain = useMemo(
    () => logDomain(points.map((p) => p.value).filter((v): v is number => v != null && v > 0)),
    [points],
  );

  const fmt = metric === "ms" ? fmtMs : fmtGbps;
  const valueAt = (cat: number, si: number) => matrix[cat]?.[si]?.value ?? null;
  const isLocalSample = configuredSource() === "local";

  return (
    <div className="container dash">
      <div className="filters">
        {suites.length > 0 && (
          <Segmented<string>
            label={t.suite}
            value={activeSuite}
            onChange={(v) => {
              setSuite(v);
              setOpenKey(null);
            }}
            options={suites.map((s) => ({ value: s, label: s, title: s }))}
          />
        )}
        <Segmented<Metric>
          label={t.metric}
          value={metric}
          onChange={setMetric}
          options={[
            { value: "ms", label: t.latency, title: t.latency },
            { value: "gbps", label: t.throughput, title: t.throughput },
          ]}
        />
        {metric === "ms" && (
          <Select<Stat>
            label={t.stat}
            value={stat}
            onChange={setStat}
            options={STATS.map((s) => ({ value: s, label: t.stats[s] ?? s }))}
          />
        )}
        {refs.length > 1 && (
          <Select<string>
            label={t.branch}
            value={refFilter}
            onChange={setRefFilter}
            options={[{ value: ALL, label: t.all }, ...refs.map((r) => ({ value: r, label: r }))]}
          />
        )}
        {runners.length > 1 && (
          <Select<string>
            label={t.runner}
            value={runnerFilter}
            onChange={setRunnerFilter}
            options={[{ value: ALL, label: t.all }, ...runners.map((r) => ({ value: r, label: r }))]}
          />
        )}
        <PrefControls />
      </div>

      {isLocalSample && res.state === "ready" && <p className="notice">{t.sampleNotice}</p>}

      {res.state === "loading" && (
        <p className="status" role="status">
          <span className="dot" aria-hidden="true" />
          {t.loading}
        </p>
      )}
      {res.state === "error" && (
        <p className="status err" role="alert">
          {t.loadFailed}
          {res.error ? <code className="err-detail">{res.error}</code> : null}
        </p>
      )}
      {res.state === "ready" && groups.length === 0 && (
        <p className="status">{refFilter || runnerFilter ? t.emptyFiltered : t.empty}</p>
      )}

      {res.state === "ready" && groups.length > 0 && (
        <>
          <figure className="panel reveal" style={{ ["--i" as string]: 1 }}>
            <LineChart
              groups={groups}
              series={series}
              points={points}
              domain={domain}
              fmt={fmt}
              tickFmt={metric === "ms" ? fmtAxisMs : fmtAxisGbps}
              unit={t.unit[metric]}
            />
          </figure>

          <div className="panel table-wrap reveal" style={{ ["--i" as string]: 2 }}>
            <table>
              <thead>
                <tr>
                  <th>{t.version}</th>
                  <th>{t.branch}</th>
                  <th className="num">{t.runsCol}</th>
                  {series.map((s) => (
                    <th key={s.caseKey} className="num" title={s.caseKey}>
                      {s.label}
                    </th>
                  ))}
                  <th className="num">{t.lastSeen}</th>
                </tr>
              </thead>
              <tbody>
                {groups
                  .map((g, cat) => ({ g, cat }))
                  .reverse()
                  .map(({ g, cat }) => {
                    const isOpen = openKey === g.key;
                    const groupRuns = [...g.runs].reverse();
                    return (
                      <Fragment key={g.key}>
                        <tr className={`row${isOpen ? " open" : ""}`} onClick={() => setOpenKey(isOpen ? null : g.key)}>
                          <td>
                            <button
                              type="button"
                              className="expand"
                              aria-expanded={isOpen}
                              aria-label={t.runsOf(g.label)}
                            >
                              <svg viewBox="0 0 10 10" aria-hidden="true">
                                <path d="M3.5 2 6.5 5 3.5 8" fill="none" stroke="currentColor" strokeWidth="1.2" />
                              </svg>
                            </button>
                            <span
                              className="ver"
                              title={`dragonfly: ${g.dragonflyVersion} (${g.gitShortSha})\nclient: ${g.clientVersion || "-"}`}
                            >
                              {g.label}
                            </span>
                          </td>
                          <td className="muted plat">{g.refs.join(", ")}</td>
                          <td className="num">{g.runs.length}</td>
                          {series.map((s, si) => {
                            const v = valueAt(cat, si);
                            const text = v == null ? "–" : fmt(v);
                            const bts = matrix[cat]?.[si]?.btsPct;
                            return (
                              <td
                                key={s.caseKey}
                                className="num"
                                title={bts != null ? `${t.backToSource}: ${fmtPct(bts)}` : undefined}
                              >
                                <span key={text} className="swap">
                                  {text}
                                </span>
                                <Delta v={v} base={cat > 0 ? valueAt(cat - 1, si) : null} metric={metric} />
                              </td>
                            );
                          })}
                          <td className="num muted">{fmtDate(g.latest).slice(5, 16)}</td>
                        </tr>
                        <tr className={`members${isOpen ? " open" : ""}`} aria-hidden={!isOpen}>
                          <td colSpan={4 + series.length}>
                            <div className="collapse">
                              <ul>
                                {groupRuns.map((r) => {
                                  const suiteCases = (r.cases ?? []).filter((c) => c.suite === activeSuite);
                                  const rawText = suiteCases
                                    .map((c) => c.raw_report?.trim())
                                    .filter(Boolean)
                                    .join("\n\n");
                                  const showRaw = openReportId === `${r.id}:${activeSuite}`;
                                  return (
                                    <li key={r.id} className="run-item">
                                      <div className="run-row">
                                        <code>{r.id}</code>
                                        <span className="muted">{r.runner_label}</span>
                                        <span className="muted">{r.event_name}</span>
                                        <Verdict verdict={r.status} label={t.verdicts[r.status] ?? r.status} />
                                        <span className="muted">{fmtDate(r.started_at)}</span>
                                        {r.workflow_run_url && (
                                          <a
                                            className="run-link"
                                            href={r.workflow_run_url}
                                            target="_blank"
                                            rel="noreferrer"
                                            onClick={(e) => e.stopPropagation()}
                                          >
                                            {t.actionsLink}
                                          </a>
                                        )}
                                        {rawText && (
                                          <button
                                            type="button"
                                            className="raw-btn"
                                            onClick={(e) => {
                                              e.stopPropagation();
                                              setOpenReportId(showRaw ? null : `${r.id}:${activeSuite}`);
                                            }}
                                          >
                                            {showRaw ? t.hideReport : t.rawReport}
                                          </button>
                                        )}
                                      </div>
                                      {showRaw && rawText && <pre className="raw-report">{rawText}</pre>}
                                    </li>
                                  );
                                })}
                              </ul>
                            </div>
                          </td>
                        </tr>
                      </Fragment>
                    );
                  })}
              </tbody>
            </table>
          </div>
        </>
      )}
    </div>
  );
}
