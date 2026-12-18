import { useEffect, useRef, useState } from "react";
import type { SeriesDef, VersionGroup } from "./aggregate";
import { fmtDate, fmtPct } from "./data";
import { useTween } from "./motion";
import { usePrefs } from "./prefs";

const PALETTE = ["var(--s-cold)", "var(--s-seed)", "var(--s-peer)", "var(--s-local)"];
const DASHES: (string | undefined)[] = [undefined, undefined, undefined, "3 3", "6 3"];

export const seriesColor = (idx: number) => PALETTE[idx % PALETTE.length];
export const seriesDash = (idx: number) => DASHES[idx % DASHES.length];

export interface Point {
  cat: number;
  caseKey: string;
  value: number | null;
  btsPct: number | null;
  runs: number;
}

/** Tracks the rendered width so SVG text stays at its CSS size. */
function useWidth(fallback: number) {
  const ref = useRef<HTMLDivElement>(null);
  const [w, setW] = useState(fallback);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setW(Math.max(280, Math.round(e.contentRect.width))));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, w] as const;
}

const NICE = [1, 2, 5];

/** Log domain snapped outward to 1-2-5 steps. */
export function logDomain(values: number[]): [number, number] {
  const vs = values.filter((v) => v > 0);
  if (!vs.length) return [1, 10];
  let lo = Math.min(...vs);
  let hi = Math.max(...vs);
  if (hi / lo < 4) {
    const mid = Math.sqrt(lo * hi);
    lo = Math.min(lo, mid / 2);
    hi = Math.max(hi, mid * 2);
  }
  const down = (v: number) => {
    const p = 10 ** Math.floor(Math.log10(v));
    return [...NICE].reverse().map((m) => m * p).find((c) => c <= v * (1 + 1e-9)) ?? p;
  };
  const up = (v: number) => {
    const p = 10 ** Math.floor(Math.log10(v));
    return [...NICE, 10].map((m) => m * p).find((c) => c >= v * (1 - 1e-9)) ?? 10 * p;
  };
  return [down(lo / 1.25), up(hi * 1.25)];
}

function logTicks([lo, hi]: [number, number]): number[] {
  const all: number[] = [];
  for (let p = 10 ** Math.floor(Math.log10(lo)); p <= hi; p *= 10) {
    for (const m of NICE) {
      if (m * p >= lo * 0.999 && m * p <= hi * 1.001) all.push(m * p);
    }
  }
  const decades = all.filter((t) => Math.abs(Math.log10(t) - Math.round(Math.log10(t))) < 1e-9);
  return decades.length >= 3 ? decades : all;
}

const shortDate = (s: string) => fmtDate(s).slice(5, 10);

const H = 340;
const TIP_W = 310;

export function LineChart({
  groups,
  series,
  points,
  domain,
  fmt,
  tickFmt,
  unit,
}: {
  groups: VersionGroup[];
  series: SeriesDef[];
  points: Point[];
  domain: [number, number];
  fmt: (v: number) => string;
  tickFmt: (v: number) => string;
  unit: string;
}) {
  const { t: tr } = usePrefs();
  const [ref, W] = useWidth(960);
  const [hover, setHover] = useState<number | null>(null);
  const [lastHover, setLastHover] = useState(0);
  const narrow = W < 560;
  const endLabelW = Math.max(
    48,
    ...series.map((s) => [...s.label].reduce((w, ch) => w + (ch.charCodeAt(0) > 0x2e80 ? 11 : 6.8), 0)),
  );
  const M = { top: 26, right: narrow ? 16 : Math.max(112, Math.ceil(endLabelW + 34)), bottom: 40, left: 56 };
  const iw = W - M.left - M.right;
  const ih = H - M.top - M.bottom;

  const visible = points.filter((p): p is Point & { value: number } => p.value != null && p.value > 0);

  const target: Record<string, number> = {
    lo: Math.log10(domain[0]),
    hi: Math.log10(domain[1]),
    nc: Math.max(1, groups.length),
  };
  groups.forEach((g, i) => (target[`x:${g.key}`] = i));
  for (const p of visible) target[`v:${groups[p.cat].key}|${p.caseKey}`] = Math.log10(p.value);
  const t = useTween(target);
  const at = (k: string) => t[k] ?? target[k];

  const band = iw / at("nc");
  const xOf = (cat: number) => M.left + band * (at(`x:${groups[cat].key}`) + 0.5);
  const yOfLog = (lv: number) => M.top + ih * (1 - (lv - at("lo")) / (at("hi") - at("lo") || 1));
  const yOf = (p: Point) => yOfLog(at(`v:${groups[p.cat].key}|${p.caseKey}`));

  const lines = series.map((s, si) => ({
    series: s,
    si,
    pts: visible
      .filter((p) => p.caseKey === s.caseKey)
      .sort((a, b) => a.cat - b.cat)
      .map((p) => ({ x: xOf(p.cat), y: yOf(p) })),
  }));

  const labels = lines
    .filter((l) => l.pts.length)
    .map((l) => ({
      series: l.series,
      si: l.si,
      y: l.pts[l.pts.length - 1].y,
      x: l.pts[l.pts.length - 1].x,
    }))
    .sort((a, b) => a.y - b.y);
  for (let i = 1; i < labels.length; i++) labels[i].y = Math.max(labels[i].y, labels[i - 1].y + 14);
  labels.sort((a, b) => a.si - b.si);

  const ticks = logTicks(domain);
  const maxCats = Math.max(2, Math.floor(iw / 120));
  const every = Math.max(1, Math.ceil(groups.length / maxCats));

  const enter = (i: number) => {
    setHover(i);
    setLastHover(i);
  };
  const shown = hover ?? Math.min(lastHover, Math.max(0, groups.length - 1));
  const g = groups[shown];
  const cx = g ? xOf(shown) : 0;
  const rows = g
    ? series
        .map((s, si) => ({
          series: s,
          si,
          point: visible.find((p) => p.cat === shown && p.caseKey === s.caseKey),
        }))
        .filter((x): x is { series: SeriesDef; si: number; point: Point & { value: number } } => !!x.point)
    : [];
  const tipLeft = cx + 16 + TIP_W > W ? Math.max(M.left, cx - TIP_W - 16) : cx + 16;

  return (
    <div className="plot" ref={ref} onMouseLeave={() => setHover(null)}>
      <svg className="chart" width={W} height={H} role="img" aria-label={tr.chartLabel(unit)}>
        <text className="unit" x={M.left - 10} y={M.top - 12} textAnchor="end">
          {unit}
        </text>
        {ticks.map((v) => {
          const y = yOfLog(Math.log10(v));
          if (y < M.top - 2 || y > M.top + ih + 2) return null;
          return (
            <g key={v}>
              <line className="grid" x1={M.left} x2={M.left + iw} y1={y} y2={y} />
              <text className="tick" x={M.left - 10} y={y} dy="0.32em" textAnchor="end">
                {tickFmt(v)}
              </text>
            </g>
          );
        })}
        <line className="axis" x1={M.left} x2={M.left + iw} y1={M.top + ih} y2={M.top + ih} />
        {groups.map((c, i) =>
          i % every === 0 || i === groups.length - 1 ? (
            <g key={c.key} className={hover === i ? "cat on" : "cat"}>
              <line className="xtick" x1={xOf(i)} x2={xOf(i)} y1={M.top + ih} y2={M.top + ih + 4} />
              <text className="xl" x={xOf(i)} y={M.top + ih + 22} textAnchor="middle">
                {c.dragonflyVersion}
              </text>
            </g>
          ) : null,
        )}
        <line
          className={`crosshair${hover != null ? " on" : ""}`}
          x1={0}
          x2={0}
          y1={M.top}
          y2={M.top + ih}
          style={{ transform: `translateX(${cx}px)` }}
        />
        {lines.map((l) =>
          l.pts.length > 1 ? (
            <polyline
              key={l.series.caseKey}
              className="line"
              points={l.pts.map((p) => `${p.x},${p.y}`).join(" ")}
              style={{ animationDelay: `${l.si * 70}ms`, stroke: seriesColor(l.si) }}
              strokeDasharray={seriesDash(l.si)}
            />
          ) : null,
        )}
        {visible.map((p) => {
          const si = series.findIndex((s) => s.caseKey === p.caseKey);
          const color = seriesColor(Math.max(0, si));
          const x = xOf(p.cat);
          const y = yOf(p);
          const on = hover === p.cat;
          return (
            <g key={`${groups[p.cat].key}|${p.caseKey}`} className="pt" style={{ animationDelay: `${200 + si * 70}ms` }}>
              <rect
                className={on ? "mk on" : "mk"}
                x={x - 3}
                y={y - 3}
                width={6}
                height={6}
                style={{ fill: on ? color : "var(--bg)", stroke: color }}
                strokeWidth={1.25}
              />
            </g>
          );
        })}
        {!narrow &&
          labels.map((l) => (
            <g key={l.series.caseKey} className="dl" style={{ transform: `translate(${M.left + iw + 14}px, ${l.y}px)` }}>
              <rect x={0} y={-3} width={6} height={6} style={{ fill: seriesColor(l.si) }} />
              <text x={12} y={0} dy="0.32em">
                {l.series.label}
              </text>
            </g>
          ))}
        {groups.map((c, i) => (
          <rect
            key={c.key}
            className="hit"
            x={M.left + (iw / groups.length) * i}
            y={0}
            width={iw / groups.length}
            height={H}
            tabIndex={0}
            aria-label={c.label}
            onMouseEnter={() => enter(i)}
            onFocus={() => enter(i)}
            onBlur={() => setHover(null)}
            onClick={() => enter(i)}
          />
        ))}
      </svg>
      {narrow && (
        <div className="legend" aria-hidden="true">
          {series.map((s, si) => (
            <span key={s.caseKey}>
              <i style={{ background: seriesColor(si) }} />
              {s.label}
            </span>
          ))}
        </div>
      )}
      {g && (
        <div
          className={`tip${hover != null ? " on" : ""}`}
          role="status"
          aria-hidden={hover == null}
          style={{ transform: `translate3d(${tipLeft}px, ${M.top}px, 0)` }}
        >
          <div className="tip-head">{g.label}</div>
          <dl className="tip-stack">
            <div>
              <dt>dragonfly</dt>
              <dd>
                {g.dragonflyVersion} <span className="muted">{g.gitShortSha}</span>
              </dd>
            </div>
            {g.clientVersion && (
              <div>
                <dt>client</dt>
                <dd>{g.clientVersion}</dd>
              </div>
            )}
          </dl>
          <table>
            <tbody>
              {rows.map(({ series: s, si, point }) => (
                <tr key={s.caseKey}>
                  <td>
                    <span className="key">
                      <i style={{ background: seriesColor(si) }} />
                      {s.label}
                    </span>
                  </td>
                  <td className="v">{fmt(point.value)}</td>
                  <td className="muted">
                    {point.btsPct != null ? `${tr.backToSource} ${fmtPct(point.btsPct)}` : `n=${point.runs}`}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <ul className="tip-meta">
            {g.runners.map((rn) => (
              <li key={rn.label}>
                {rn.label}
                <span className="muted"> · {tr.runs(rn.runs)}</span>
              </li>
            ))}
            <li className="muted">
              {g.refs.join(", ")} · {shortDate(g.first)}
              {shortDate(g.first) !== shortDate(g.latest) ? ` – ${shortDate(g.latest)}` : ""}
            </li>
          </ul>
        </div>
      )}
    </div>
  );
}
