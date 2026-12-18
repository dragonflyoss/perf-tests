import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

export type Theme = "light" | "dark";
export type Lang = "en" | "zh";

/** localStorage keys; index.html reads the same keys before first paint. */
export const THEME_KEY = "dfperf.theme";
export const LANG_KEY = "dfperf.lang";

const read = (k: string) => {
  try {
    return localStorage.getItem(k);
  } catch {
    return null;
  }
};
const write = (k: string, v: string) => {
  try {
    localStorage.setItem(k, v);
  } catch {
    /* private mode: keep the in-memory choice */
  }
};

/** Light unless the user saved a choice; prefers-color-scheme is deliberately ignored. */
export const initialTheme = (): Theme => (read(THEME_KEY) === "dark" ? "dark" : "light");

/** Saved choice, else zh* browser languages get Chinese, everything else English. */
export function initialLang(): Lang {
  const saved = read(LANG_KEY);
  if (saved === "zh" || saved === "en") return saved;
  const nav =
    typeof navigator === "undefined"
      ? []
      : navigator.languages?.length
        ? navigator.languages
        : [navigator.language];
  return /^zh(-|_|$)/i.test(nav[0] ?? "") ? "zh" : "en";
}

const THEME_COLOR: Record<Theme, string> = { light: "#ffffff", dark: "#000000" };

export function applyTheme(theme: Theme) {
  const el = document.documentElement;
  el.dataset.theme = theme;
  el.style.colorScheme = theme;
  document.querySelector('meta[name="theme-color"]')?.setAttribute("content", THEME_COLOR[theme]);
}

const en = {
  links: "Links",
  suite: "Suite",
  stat: "Stat",
  metric: "Metric",
  branch: "Branch",
  runner: "Runner",
  all: "all",
  latency: "latency",
  throughput: "Gbps",
  backToSource: "BTS %",
  stats: {
    avg: "avg",
    med: "med",
    p90: "p90",
    p95: "p95",
    p99: "p99",
    min: "min",
    max: "max",
  } as Record<string, string>,
  verdicts: { PASS: "PASS", FAIL: "FAIL" } as Record<string, string>,
  version: "Version",
  runsCol: "Runs",
  lastSeen: "Last seen",
  loading: "Loading",
  loadFailed: "Failed to load benchmark results",
  empty: "No published benchmark runs yet.",
  emptyFiltered: "No benchmark runs match the current filters.",
  runsOf: (label: string) => `Runs of ${label}`,
  runs: (n: number) => `${n} ${n === 1 ? "run" : "runs"}`,
  sampleNotice: "Showing local sample data (VITE_SUPABASE_URL / VITE_SUPABASE_ANON_KEY not set).",
  rawReport: "Report",
  hideReport: "Hide",
  actionsLink: "CI Run",
  unit: { ms: "ms", gbps: "Gbps" },
  chartLabel: (unit: string) => `${unit} by version, log scale`,
  theme: "Theme",
  light: "Light theme",
  dark: "Dark theme",
  language: "Language",
};

export type Dict = typeof en;

const zh: Dict = {
  links: "链接",
  suite: "套件",
  stat: "统计",
  metric: "指标",
  branch: "分支",
  runner: "环境",
  all: "全部",
  latency: "延迟",
  throughput: "吞吐",
  backToSource: "回源率",
  stats: {
    avg: "平均",
    med: "中位",
    p90: "p90",
    p95: "p95",
    p99: "p99",
    min: "最小",
    max: "最大",
  },
  verdicts: { PASS: "通过", FAIL: "失败" },
  version: "版本",
  runsCol: "次数",
  lastSeen: "最近",
  loading: "加载中",
  loadFailed: "结果加载失败",
  empty: "暂无已发布的性能测试数据。",
  emptyFiltered: "当前筛选条件下没有匹配的测试记录。",
  runsOf: (label: string) => `${label} 的运行记录`,
  runs: (n: number) => `${n} 次运行`,
  sampleNotice: "当前展示本地样例数据（未配置 VITE_SUPABASE_URL / VITE_SUPABASE_ANON_KEY）。",
  rawReport: "报告",
  hideReport: "收起",
  actionsLink: "CI 日志",
  unit: { ms: "ms", gbps: "Gbps" },
  chartLabel: (unit: string) => `各版本的${unit === "ms" ? "延迟" : "吞吐"}（${unit}），对数坐标`,
  theme: "主题",
  light: "浅色主题",
  dark: "深色主题",
  language: "语言",
};

export const DICTS: Record<Lang, Dict> = { en, zh };

interface Prefs {
  theme: Theme;
  setTheme: (t: Theme) => void;
  lang: Lang;
  setLang: (l: Lang) => void;
  t: Dict;
}

const Ctx = createContext<Prefs | null>(null);

export function PrefsProvider({ children }: { children: ReactNode }) {
  const [theme, setThemeState] = useState<Theme>(initialTheme);
  const [lang, setLangState] = useState<Lang>(initialLang);

  useEffect(() => applyTheme(theme), [theme]);
  useEffect(() => {
    document.documentElement.lang = lang === "zh" ? "zh-CN" : "en";
  }, [lang]);

  const setTheme = useCallback((t: Theme) => {
    write(THEME_KEY, t);
    setThemeState(t);
  }, []);
  const setLang = useCallback((l: Lang) => {
    write(LANG_KEY, l);
    setLangState(l);
  }, []);

  const value = useMemo(() => ({ theme, setTheme, lang, setLang, t: DICTS[lang] }), [theme, setTheme, lang, setLang]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function usePrefs(): Prefs {
  const p = useContext(Ctx);
  if (!p) throw new Error("usePrefs outside PrefsProvider");
  return p;
}
