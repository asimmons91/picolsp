#!/usr/bin/env node
// Compare `benchstat -format csv` output against PicoLSP's regression policy.
import * as fs from "node:fs";
import { pathToFileURL } from "node:url";

export const THRESHOLDS = {
  "sec/op": { failPercent: 25, warnMinPercent: 15, warnMaxPercent: 25 },
  "B/op": { failPercent: 30 },
  "allocs/op": { failPercent: 30 },
};

function parseNumericCell(text) {
  const trimmed = String(text ?? "").trim();
  if (!/^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$/.test(trimmed)) {
    return null;
  }
  const value = Number(trimmed);
  return Number.isFinite(value) ? value : null;
}

export function parseBenchstatCSV(text) {
  const rows = [];
  let metric = null;
  let pkg = "";
  for (const rawLine of String(text).split(/\r?\n/)) {
    const line = rawLine.trimEnd();
    if (line === "") {
      continue;
    }
    if (line.startsWith("pkg:")) {
      pkg = line.slice(4).trim();
      continue;
    }
    if (line.startsWith("goos:") || line.startsWith("goarch:") || line.startsWith("cpu:")) {
      continue;
    }
    const cells = line.split(",");
    if (cells[0] === "" && cells[1] && cells[1] !== "CI") {
      // Metric table header: keep only gated metrics; unknown tables such as
      // B/s (emitted for SetBytes benchmarks) are ignored without leaking
      // their rows into the previous metric section.
      metric = Object.prototype.hasOwnProperty.call(THRESHOLDS, cells[1]) ? cells[1] : null;
      continue;
    }
    if (!metric || cells[0] === "" || cells[0] === "geomean") {
      continue;
    }
    if (cells.length < 5) {
      continue;
    }
    const name = cells[0].trim();
    const deltaText = (cells[5] ?? "").trim();
    const pText = (cells[6] ?? "").trim();
    if (deltaText === "" || pText === "") {
      continue;
    }
    const pMatch = /p=([0-9.eE+-]+)/.exec(pText);
    if (!pMatch) {
      continue;
    }
    const oldValue = parseNumericCell(cells[1]);
    const newValue = parseNumericCell(cells[3]);
    let deltaPercent = null;
    const deltaMatch = /^([+-]?\d+(?:\.\d+)?)%$/.exec(deltaText);
    if (deltaMatch) {
      deltaPercent = Number(deltaMatch[1]);
    } else if (deltaText === "?") {
      // benchstat emits "?" when the old baseline is zero. A positive new
      // value is an infinite regression; equal zeros are no change.
      if (oldValue !== null && oldValue !== 0 && newValue !== null) {
        deltaPercent = ((newValue - oldValue) / oldValue) * 100;
      } else if (newValue !== null) {
        if (newValue > 0) {
          deltaPercent = Number.POSITIVE_INFINITY;
        } else if (newValue === 0) {
          deltaPercent = 0;
        } else {
          deltaPercent = -100;
        }
      } else {
        continue;
      }
    } else if (deltaText === "~") {
      deltaPercent = 0;
    } else {
      continue;
    }
    rows.push({
      pkg,
      name,
      metric,
      deltaPercent: deltaPercent === null ? 0 : deltaPercent,
      deltaText,
      oldValue,
      newValue,
      p: Number(pMatch[1]),
      significant: Number(pMatch[1]) <= 0.05,
    });
  }
  return rows;
}

export function evaluateGate(rows, { skipSecOp = false } = {}) {
  const findings = [];
  for (const row of rows) {
    const threshold = THRESHOLDS[row.metric];
    if (!threshold || row.deltaPercent <= 0) {
      continue;
    }
    if (skipSecOp && row.metric === "sec/op") {
      continue;
    }
    const label = `${row.pkg ? `${row.pkg} ` : ""}${row.name} ${row.metric} ${row.deltaText} (p=${row.p})`;
    if (!row.significant) {
      if (row.deltaPercent > threshold.failPercent) {
        findings.push({
          severity: "warning",
          metric: row.metric,
          name: row.name,
          pkg: row.pkg,
          deltaPercent: row.deltaPercent,
          message: `${label} is not statistically significant (p > 0.05) but exceeds +${threshold.failPercent}%; noisy/manual review recommended`,
        });
      }
      continue;
    }
    if (row.deltaPercent > threshold.failPercent) {
      findings.push({
        severity: "failure",
        metric: row.metric,
        name: row.name,
        pkg: row.pkg,
        deltaPercent: row.deltaPercent,
        message: `${label} exceeds +${threshold.failPercent}% regression gate`,
      });
    } else if (
      row.metric === "sec/op" &&
      row.deltaPercent >= threshold.warnMinPercent &&
      row.deltaPercent <= threshold.warnMaxPercent
    ) {
      findings.push({
        severity: "warning",
        metric: row.metric,
        name: row.name,
        pkg: row.pkg,
        deltaPercent: row.deltaPercent,
        message: `${label} is in the +${threshold.warnMinPercent}-${threshold.warnMaxPercent}% warning range`,
      });
    }
  }
  return findings;
}

function takeValue(argv, index, flag) {
  const value = argv[index + 1];
  if (value === undefined || value === "" || value.startsWith("-")) {
    throw new Error(`missing value for ${flag}`);
  }
  return value;
}

function parseArgs(argv) {
  const inputs = [];
  let skipSecOp = false;
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--baseline" || arg === "--current" || arg === "--input") {
      inputs.push(takeValue(argv, i, arg));
      i++;
    } else if (arg === "--skip-sec-op") {
      skipSecOp = true;
    } else if (arg === "--help" || arg === "-h") {
      console.log("usage: benchmark-gate.mjs [--skip-sec-op] <benchstat-csv-file> [...]");
      process.exit(0);
    } else if (!arg.startsWith("-")) {
      inputs.push(arg);
    } else {
      throw new Error(`unknown option: ${arg}`);
    }
  }
  if (inputs.length === 0) {
    throw new Error("at least one benchstat CSV input file is required");
  }
  return { inputs, skipSecOp };
}

function readMaybeFile(value) {
  if (value.includes("\n")) {
    return value;
  }
  if (!fs.existsSync(value)) {
    throw new Error(`benchmark CSV input not found: ${value}`);
  }
  return fs.readFileSync(value, "utf8");
}

export function runCli(argv = process.argv.slice(2)) {
  const { inputs, skipSecOp } = parseArgs(argv);
  const rows = [];
  for (const input of inputs) {
    rows.push(...parseBenchstatCSV(readMaybeFile(input)));
  }
  if (rows.length === 0) {
    throw new Error("no benchmark measurements found in benchstat CSV input");
  }
  const findings = evaluateGate(rows, { skipSecOp });
  const githubActions = process.env.GITHUB_ACTIONS === "true";
  for (const finding of findings) {
    if (finding.severity === "failure") {
      console.error(`${githubActions ? "::error::" : "FAIL: "}${finding.message}`);
    } else {
      console.log(`${githubActions ? "::warning::" : "WARN: "}${finding.message}`);
    }
  }
  const failures = findings.filter((finding) => finding.severity === "failure");
  const warnings = findings.filter((finding) => finding.severity === "warning");
  console.log(
    `Benchmark gate: ${failures.length} failure(s), ${warnings.length} warning(s) across ${rows.length} measurement(s).`,
  );
  return failures.length > 0 ? 1 : 0;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    process.exitCode = runCli();
  } catch (err) {
    console.error(`benchmark-gate: ${err instanceof Error ? err.message : String(err)}`);
    process.exitCode = 2;
  }
}
