import assert from "node:assert/strict";
import test from "node:test";

import {
  evaluateGate,
  parseBenchstatCSV,
  runCli,
} from "./benchmark-gate.mjs";

const sampleCSV = `goos: linux
goarch: amd64
pkg: github.com/asimmons91/picolsp/internal/lexer
cpu: TestCPU
,/tmp/base.txt,,/tmp/new.txt,,,
,sec/op,CI,sec/op,CI,vs base,P
BenchmarkLexMaxCart-8,1.0e-04,2%,1.3e-04,2%,+30.00%,p=0.000 n=10
BenchmarkStable-8,1.0e-04,2%,1.05e-04,2%,+5.00%,p=0.000 n=10
geomean,1.0e-04,,1.3e-04,,+30.00%,

/tmp/base.txt,,/tmp/new.txt,,,
,B/s,CI,B/s,CI,vs base,P
BenchmarkLexMaxCart-8,1000000,0%,2000000,0%,+100.00%,p=0.000 n=10

,/tmp/base.txt,,/tmp/new.txt,,,
,B/op,CI,B/op,CI,vs base,P
BenchmarkLexMaxCart-8,100,0%,140,0%,+40.00%,p=0.000 n=10
BenchmarkNoise-8,100,0%,140,0%,+40.00%,p=0.200 n=10

,/tmp/base.txt,,/tmp/new.txt,,,
,allocs/op,CI,allocs/op,CI,vs base,P
BenchmarkLexMaxCart-8,10,0%,12,0%,+20.00%,p=0.000 n=10
`;

test("parses benchstat CSV metric sections and ignores geomean", () => {
  const rows = parseBenchstatCSV(sampleCSV);
  assert.equal(rows.length, 5); // B/s rows are ignored
  assert.equal(rows[0].metric, "sec/op");
  assert.equal(rows[0].name, "BenchmarkLexMaxCart-8");
  assert.equal(rows[0].deltaPercent, 30);
  assert.equal(rows[0].pkg, "github.com/asimmons91/picolsp/internal/lexer");
  assert.equal(rows[0].significant, true);
  assert.equal(rows[1].significant, true);
});

test("applies sec/op 25% fail and 15-25% warning thresholds", () => {
  const rows = [
    { pkg: "", name: "BenchFail", metric: "sec/op", deltaPercent: 25.01, deltaText: "+25.01%", p: 0.001, significant: true },
    { pkg: "", name: "BenchWarn", metric: "sec/op", deltaPercent: 20, deltaText: "+20.00%", p: 0.001, significant: true },
    { pkg: "", name: "BenchEdge", metric: "sec/op", deltaPercent: 15, deltaText: "+15.00%", p: 0.001, significant: true },
    { pkg: "", name: "BenchImprove", metric: "sec/op", deltaPercent: -30, deltaText: "-30.00%", p: 0.001, significant: true },
    { pkg: "", name: "BenchNoise", metric: "sec/op", deltaPercent: 40, deltaText: "+40.00%", p: 0.2, significant: false },
  ];
  const findings = evaluateGate(rows);
  assert.equal(findings.filter((f) => f.severity === "failure").length, 1);
  assert.equal(findings.filter((f) => f.severity === "warning").length, 3);
  assert.equal(findings[0].name, "BenchFail");
  assert.equal(findings.filter((f) => f.name === "BenchNoise" && f.severity === "warning").length, 1);
});

test("applies B/op and allocs/op 30% fail thresholds", () => {
  const rows = parseBenchstatCSV(sampleCSV);
  const findings = evaluateGate(rows);
  const failures = findings.filter((f) => f.severity === "failure");
  assert.equal(failures.filter((f) => f.metric === "B/op").length, 1);
  assert.equal(failures.filter((f) => f.metric === "allocs/op").length, 0);
  const noisy = findings.filter((f) => f.name === "BenchmarkNoise-8");
  assert.equal(noisy.length, 1);
  assert.equal(noisy[0].severity, "warning");
});

function quietly(fn) {
  const logs = [];
  const errors = [];
  const oldLog = console.log;
  const oldError = console.error;
  console.log = (...args) => logs.push(args.join(" "));
  console.error = (...args) => errors.push(args.join(" "));
  try {
    return { result: fn(), logs, errors };
  } finally {
    console.log = oldLog;
    console.error = oldError;
  }
}

test("--skip-sec-op ignores timing regressions but keeps allocation gates", () => {
  const rows = parseBenchstatCSV(sampleCSV);
  const findings = evaluateGate(rows, { skipSecOp: true });
  assert.equal(findings.some((f) => f.metric === "sec/op"), false);
  assert.equal(findings.filter((f) => f.severity === "failure").length, 1);
  assert.equal(findings.find((f) => f.severity === "failure").metric, "B/op");
  const allocationOnly = sampleCSV
    .replace("100,0%,140,0%,+40.00%,p=0.000", "100,0%,110,0%,+10.00%,p=0.000")
    .replace("100,0%,140,0%,+40.00%,p=0.200", "100,0%,110,0%,+10.00%,p=0.200");
  const pass = quietly(() => runCli(["--skip-sec-op", allocationOnly]));
  assert.equal(pass.result, 0);
});

test("evaluates zero-baseline ? deltas instead of skipping regressions", () => {
  const zeroBaselineCSV = `pkg: example/pkg
,/tmp/base.txt,,/tmp/new.txt,,,
,B/op,CI,B/op,CI,vs base,P
BenchmarkZeroToTen-8,0,0%,10,0%,?,p=0.000 n=10
BenchmarkZeroToZero-8,0,0%,0,0%,?,p=0.000 n=10
`;
  const rows = parseBenchstatCSV(zeroBaselineCSV);
  assert.equal(rows.length, 2);
  assert.equal(rows[0].deltaText, "?");
  assert.equal(rows[0].oldValue, 0);
  assert.equal(rows[0].newValue, 10);
  assert.equal(rows[0].deltaPercent, Number.POSITIVE_INFINITY);
  assert.equal(rows[1].deltaPercent, 0);
  const findings = evaluateGate(rows);
  assert.equal(findings.filter((f) => f.severity === "failure").length, 1);
  assert.equal(findings[0].name, "BenchmarkZeroToTen-8");
  const result = quietly(() => runCli([zeroBaselineCSV]));
  assert.equal(result.result, 1);
  assert(result.errors.some((line) => line.includes("BenchmarkZeroToTen-8")));
});

test("rejects missing and flag-like CLI option values", () => {
  assert.throws(() => runCli(["--baseline"]), /missing value for --baseline/);
  assert.throws(() => runCli(["--baseline", "--skip-sec-op"]), /missing value for --baseline/);
  assert.throws(() => runCli(["--input", "-x"]), /missing value for --input/);
});

test("CLI exits non-zero on failures and zero on warnings", () => {
  const fail = quietly(() => runCli([sampleCSV]));
  assert.equal(fail.result, 1);
  assert(fail.errors.some((line) => line.includes("BenchmarkLexMaxCart-8")));
  const warningOnly = sampleCSV
    .replace(/\+30\.00%,p=0\.000/g, "+20.00%,p=0.000")
    .replace(/\+40\.00%,p=0\.000/g, "+10.00%,p=0.000");
  const warn = quietly(() => runCli([warningOnly]));
  assert.equal(warn.result, 0);
  assert(warn.logs.some((line) => line.includes("warning")));
  assert.throws(() => runCli(["does-not-exist.csv"]), /not found/);
});
