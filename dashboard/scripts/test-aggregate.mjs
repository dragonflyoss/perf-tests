import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { describe, it } from "node:test";
import { aggregateCell, groupVersions, refsOf, runnersOf, seriesOf, suitesOf } from "../src/aggregate.ts";

const sampleRuns = JSON.parse(readFileSync(new URL("../public/data/runs.json", import.meta.url), "utf8"));

describe("aggregate", () => {
  it("lists suites in canonical order", () => {
    assert.deepEqual(suitesOf(sampleRuns), ["file-bench", "dfget-bench"]);
  });

  it("orders series by size and mode", () => {
    const fileSeries = seriesOf(sampleRuns, "file-bench");
    assert.deepEqual(
      fileSeries.map((s) => s.caseKey),
      ["file-bench:10m", "file-bench:1g"],
    );

    const dfgetSeries = seriesOf(sampleRuns, "dfget-bench");
    assert.deepEqual(
      dfgetSeries.map((s) => s.label),
      ["10m · random", "10m · repeat"],
    );
  });

  it("groups runs by git_sha + client_version chronologically", () => {
    const groups = groupVersions(sampleRuns, { suite: "file-bench" });
    assert.equal(groups.length, 2);
    assert.equal(groups[0].dragonflyVersion, "v2.5.3");
    assert.equal(groups[1].dragonflyVersion, "v2.5.4");
    assert.deepEqual(refsOf(sampleRuns), ["main"]);
    assert.deepEqual(runnersOf(sampleRuns), ["cncf-ubuntu-24-96-x86"]);
  });

  it("aggregates latency and throughput across runs in a group", () => {
    const dup = [sampleRuns[1], { ...sampleRuns[1], id: "sample-20261217-2", started_at: "2026-12-17T07:00:00Z" }];
    const groups = groupVersions(dup, { suite: "file-bench" });
    assert.equal(groups.length, 1);
    assert.equal(groups[0].runs.length, 2);

    const avgCell = aggregateCell(groups[0].runs, "file-bench:1g", "ms", "avg");
    assert.equal(avgCell.runs, 2);
    assert.equal(avgCell.value, 4725.6);
    assert.equal(avgCell.btsPct, 33.33);

    const gbpsCell = aggregateCell(groups[0].runs, "file-bench:1g", "gbps", "avg");
    assert.equal(gbpsCell.value, 2.26);
  });

  it("excludes failed cases from metric averages", () => {
    const failed = {
      ...sampleRuns[1],
      id: "sample-20261217-fail",
      started_at: "2026-12-17T07:00:00Z",
      status: "FAIL",
      cases: sampleRuns[1].cases.map((c) =>
        c.case_key === "file-bench:1g"
          ? { ...c, status: "FAIL", latency_avg_ms: 1, throughput_gbps: 100, back_to_source_pct: 100, failed_pct: 100 }
          : c,
      ),
    };
    const pass = sampleRuns[1].cases.find((c) => c.case_key === "file-bench:1g");

    const avgCell = aggregateCell([sampleRuns[1], failed], "file-bench:1g", "ms", "avg");
    assert.equal(avgCell.runs, 1);
    assert.equal(avgCell.value, 4725.6);
    assert.equal(avgCell.btsPct, 33.33);
    assert.equal(avgCell.failedPct, (pass.failed_pct + 100) / 2);

    const onlyFailed = aggregateCell([failed], "file-bench:1g", "gbps", "avg");
    assert.equal(onlyFailed.runs, 0);
    assert.equal(onlyFailed.value, null);
    assert.equal(onlyFailed.btsPct, null);
  });
});
