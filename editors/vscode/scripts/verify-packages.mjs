#!/usr/bin/env node
// Inspect packaged VSIXs for all six targets and verify bundled binaries.
import { spawnSync } from "node:child_process";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const extensionRoot = path.resolve(here, "..");
const packageJson = JSON.parse(fs.readFileSync(path.join(extensionRoot, "package.json"), "utf8"));
const version = packageJson.version;

const TARGETS = [
  { vsce: "win32-x64", goos: "windows", goarch: "amd64" },
  { vsce: "win32-arm64", goos: "windows", goarch: "arm64" },
  { vsce: "linux-x64", goos: "linux", goarch: "amd64" },
  { vsce: "linux-arm64", goos: "linux", goarch: "arm64" },
  { vsce: "darwin-x64", goos: "darwin", goarch: "amd64" },
  { vsce: "darwin-arm64", goos: "darwin", goarch: "arm64" },
];

function parseArgs(argv) {
  const opts = {
    outDir: path.join(extensionRoot, "artifacts"),
    targets: TARGETS.map((t) => t.vsce),
    serverVersion: version,
  };
  for (let i = 0; i < argv.length; i++) {
    switch (argv[i]) {
      case "--out-dir":
        opts.outDir = path.resolve(process.cwd(), argv[++i]);
        break;
      case "--targets":
        opts.targets = argv[++i].split(",").filter(Boolean);
        break;
      case "--server-version":
        opts.serverVersion = argv[++i];
        break;
      case "--help":
        console.log("usage: node scripts/verify-packages.mjs [--out-dir artifacts] [--targets a,b] [--server-version ver]");
        process.exit(0);
        break;
      default:
        throw new Error(`unknown option: ${argv[i]}`);
    }
  }
  return opts;
}

function run(command, args, options = {}) {
  const result = spawnSync(command, args, { encoding: "utf8", maxBuffer: 256 * 1024 * 1024, ...options });
  if (result.status !== 0) {
    throw new Error(`${command} ${args.join(" ")} failed (exit ${result.status})\n${result.stderr ?? ""}`);
  }
  return result;
}

function hostTarget() {
  const plat = process.platform === "win32" ? "win32" : process.platform === "linux" ? "linux" : process.platform === "darwin" ? "darwin" : undefined;
  const arch = process.arch === "x64" || process.arch === "arm64" ? process.arch : undefined;
  return plat && arch ? `${plat}-${arch}` : undefined;
}

function checkMagic(data, target, label) {
  if (target.goos === "linux") {
    if (!(data[0] === 0x7f && data[1] === 0x45 && data[2] === 0x4c && data[3] === 0x46)) {
      throw new Error(`${label}: expected ELF binary for linux`);
    }
  } else if (target.goos === "windows") {
    if (!(data[0] === 0x4d && data[1] === 0x5a)) {
      throw new Error(`${label}: expected PE/MZ binary for windows`);
    }
  } else if (target.goos === "darwin") {
    const hex = data.subarray(0, 4).toString("hex");
    const macho = new Set(["feedfacf", "feedface", "cefaedfe", "cffaedfe", "cafebabe", "bebafeca"]);
    if (!macho.has(hex)) {
      throw new Error(`${label}: expected Mach-O binary for darwin (got ${hex})`);
    }
  }
}

function verifyTarget(target, vsixPath, expectedVersion) {
  if (!fs.existsSync(vsixPath)) {
    throw new Error(`missing VSIX ${vsixPath}`);
  }
  const listed = run("unzip", ["-Z1", vsixPath]).stdout.split(/\r?\n/).filter(Boolean);
  const lowerListed = new Set(listed.map((name) => name.toLowerCase()));
  const required = [
    "extension/package.json",
    "extension/dist/extension.js",
    "extension/syntaxes/pico8.tmLanguage.json",
    "extension/language-configuration.json",
    "extension/readme.md",
    "extension/changelog.md",
    "extension/license.txt",
  ];
  for (const name of required) {
    const present = name.endsWith(".md") || name.endsWith("license.txt")
      ? lowerListed.has(name)
      : listed.includes(name);
    if (!present) {
      throw new Error(`${path.basename(vsixPath)} missing ${name}`);
    }
  }
  const exeName = target.goos === "windows" ? "picolsp.exe" : "picolsp";
  const expectedBinary = `extension/bin/${target.vsce}/${exeName}`;
  if (!listed.includes(expectedBinary)) {
    throw new Error(`${path.basename(vsixPath)} missing ${expectedBinary}`);
  }
  const binEntries = listed.filter((name) => name.startsWith("extension/bin/"));
  if (binEntries.length !== 1) {
    throw new Error(`${path.basename(vsixPath)} must contain exactly one bundled binary, got ${binEntries.join(", ")}`);
  }
  const extractDir = fs.mkdtempSync(path.join(os.tmpdir(), `picolsp-verify-${target.vsce}-`));
  try {
    run("unzip", ["-q", vsixPath, expectedBinary, "-d", extractDir]);
    const extracted = path.join(extractDir, expectedBinary);
    const data = fs.readFileSync(extracted);
    if (data.length < 1024 * 1024) {
      throw new Error(`${path.basename(vsixPath)}: bundled binary unexpectedly small (${data.length} bytes)`);
    }
    checkMagic(data, target, path.basename(vsixPath));
    if (hostTarget() === target.vsce) {
      const local = path.join(extractDir, exeName);
      fs.copyFileSync(extracted, local);
      fs.chmodSync(local, 0o755);
      const version = JSON.parse(run(local, ["version", "--json"]).stdout);
      if (
        version.serverVersion !== expectedVersion ||
        version.pico8Version !== "0.2.7" ||
        !Array.isArray(version.budgetProtocolVersions) ||
        version.budgetProtocolVersions[0] !== 1
      ) {
        throw new Error(`${path.basename(vsixPath)}: unexpected bundled version JSON ${JSON.stringify(version)}`);
      }
    }
    console.log(`verified ${path.basename(vsixPath)} (${target.vsce}, ${data.length} bytes)`);
  } finally {
    fs.rmSync(extractDir, { recursive: true, force: true });
  }
}

function main() {
  const opts = parseArgs(process.argv.slice(2));
  const selected = TARGETS.filter((t) => opts.targets.includes(t.vsce));
  if (selected.length === 0) {
    throw new Error("no targets selected");
  }
  for (const target of selected) {
    const vsixPath = path.join(opts.outDir, `picolsp-${version}-${target.vsce}.vsix`);
    verifyTarget(target, vsixPath, opts.serverVersion);
  }
  console.log(`All ${selected.length} package target(s) verified.`);
}

try {
  main();
} catch (err) {
  console.error(`package verification failed: ${err instanceof Error ? err.message : String(err)}`);
  process.exit(1);
}
