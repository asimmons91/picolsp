#!/usr/bin/env node
// Validate GoReleaser server release artifacts (archives, checksums, SBOM,
// host-host execution) for the local dry run.
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { fileURLToPath } from "node:url";
import { extractArchive, readArchiveEntries } from "./archive.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, "..");

const TARGETS = [
  { goos: "linux", goarch: "amd64", ext: ".tar.gz" },
  { goos: "linux", goarch: "arm64", ext: ".tar.gz" },
  { goos: "darwin", goarch: "amd64", ext: ".tar.gz" },
  { goos: "darwin", goarch: "arm64", ext: ".tar.gz" },
  { goos: "windows", goarch: "amd64", ext: ".zip" },
  { goos: "windows", goarch: "arm64", ext: ".zip" },
];

function takeValue(argv, index, flag) {
  const value = argv[index + 1];
  if (value === undefined || value === "" || value.startsWith("-")) {
    throw new Error(`missing value for ${flag}`);
  }
  return value;
}

function validateVersion(version) {
  const match = /^(\d+\.\d+\.\d+)(?:-([0-9A-Za-z.-]+))?(?:\+([0-9A-Za-z.-]+))?$/.exec(version);
  if (!match) {
    throw new Error(`invalid version: ${version}`);
  }
  for (const part of [match[2], match[3]]) {
    if (part && (part.includes("..") || part.startsWith(".") || part.endsWith("."))) {
      throw new Error(`invalid version: ${version}`);
    }
  }
}

function parseArgs(argv) {
  const opts = { dist: path.join(repoRoot, "dist"), version: undefined };
  for (let i = 0; i < argv.length; i++) {
    switch (argv[i]) {
      case "--dist":
        opts.dist = path.resolve(process.cwd(), takeValue(argv, i, argv[i]));
        i++;
        break;
      case "--version":
        opts.version = takeValue(argv, i, argv[i]);
        i++;
        break;
      case "--help":
        console.log("usage: verify-release-assets.mjs [--dist dist] [--version version]");
        process.exit(0);
        break;
      default:
        throw new Error(`unknown option: ${argv[i]}`);
    }
  }
  if (!opts.version) {
    const metadataPath = path.join(opts.dist, "metadata.json");
    if (!fs.existsSync(metadataPath)) {
      throw new Error(`metadata.json not found in ${opts.dist}; pass --version`);
    }
    opts.version = JSON.parse(fs.readFileSync(metadataPath, "utf8")).version;
  }
  validateVersion(opts.version);
  return opts;
}

function run(command, args, options = {}) {
  const result = spawnSync(command, args, { encoding: "utf8", maxBuffer: 256 * 1024 * 1024, ...options });
  if (result.status !== 0) {
    throw new Error(`${command} ${args.join(" ")} failed (exit ${result.status})\n${result.stderr ?? ""}`);
  }
  return result;
}

function sha256File(file) {
  return createHash("sha256").update(fs.readFileSync(file)).digest("hex");
}

function parseChecksums(file) {
  const out = new Map();
  for (const line of fs.readFileSync(file, "utf8").split(/\r?\n/)) {
    const match = /^([0-9a-fA-F]{64})[ \t]+(.+)$/.exec(line);
    if (match) {
      out.set(match[2].trim(), match[1].toLowerCase());
    }
  }
  return out;
}

function archiveEntries(archivePath, ext) {
  return readArchiveEntries(archivePath, ext).map((entry) => entry.name);
}

function hostTarget() {
  const plat = process.platform === "win32" ? "windows" : process.platform === "linux" ? "linux" : process.platform === "darwin" ? "darwin" : undefined;
  const arch = process.arch === "x64" ? "amd64" : process.arch === "arm64" ? "arm64" : undefined;
  return plat && arch ? { goos: plat, goarch: arch } : undefined;
}

function verify(version, dist) {
  const checksums = parseChecksums(path.join(dist, "checksums.txt"));
  const expectedFiles = [
    ...TARGETS.map((t) => `picolsp_${version}_${t.goos}_${t.goarch}${t.ext}`),
    `picolsp_${version}_sbom.cdx.json`,
  ];
  for (const name of expectedFiles) {
    const filePath = path.join(dist, name);
    if (!fs.existsSync(filePath)) {
      throw new Error(`missing release artifact: ${name}`);
    }
    const expected = checksums.get(name);
    if (!expected) {
      throw new Error(`checksums.txt missing entry for ${name}`);
    }
    const actual = sha256File(filePath);
    if (actual !== expected) {
      throw new Error(`checksum mismatch for ${name}: expected ${expected}, got ${actual}`);
    }
  }
  for (const target of TARGETS) {
    const asset = `picolsp_${version}_${target.goos}_${target.goarch}${target.ext}`;
    const entries = archiveEntries(path.join(dist, asset), target.ext);
    const normalized = entries.map((entry) => entry.replace(/^\.\//, ""));
    const binary = target.goos === "windows" ? "picolsp.exe" : "picolsp";
    for (const required of [binary, "LICENSE", "README.md"]) {
      if (!normalized.includes(required)) {
        throw new Error(`${asset} missing root entry ${required} (entries: ${entries.join(", ")})`);
      }
    }
    if (normalized.some((entry) => entry.includes("/"))) {
      throw new Error(`${asset} must keep binary/LICENSE/README at archive root`);
    }
    console.log(`archive ok: ${asset} (${entries.join(", ")})`);
  }
  const sbomPath = path.join(dist, `picolsp_${version}_sbom.cdx.json`);
  const sbom = JSON.parse(fs.readFileSync(sbomPath, "utf8"));
  if (sbom.bomFormat !== "CycloneDX" || !String(sbom.specVersion ?? "").startsWith("1.")) {
    throw new Error("SBOM is not CycloneDX JSON");
  }
  if (!sbom.metadata || sbom.metadata.component?.name !== "picolsp") {
    throw new Error("SBOM metadata component does not identify picolsp");
  }
  const componentNames = (sbom.components ?? []).map((c) => c.name ?? "");
  if (!componentNames.some((name) => name.includes("go-json-experiment/json"))) {
    throw new Error("SBOM does not list Go module dependencies");
  }
  console.log(`SBOM ok: ${path.basename(sbomPath)} (${componentNames.length} components, CycloneDX ${sbom.specVersion})`);

  const host = hostTarget();
  if (host) {
    const target = TARGETS.find((t) => t.goos === host.goos && t.goarch === host.goarch);
    if (target) {
      const asset = `picolsp_${version}_${target.goos}_${target.goarch}${target.ext}`;
      const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "picolsp-release-verify-"));
      try {
        extractArchive(path.join(dist, asset), tmp, target.ext);
        const binaryName = target.goos === "windows" ? "picolsp.exe" : "picolsp";
        const binary = path.join(tmp, binaryName);
        if (target.goos !== "windows") {
          fs.chmodSync(binary, 0o755);
        }
        const info = JSON.parse(run(binary, ["version", "--json"]).stdout);
        if (
          info.schemaVersion !== 1 ||
          info.serverVersion !== version ||
          info.pico8Version !== "0.2.7" ||
          !Array.isArray(info.budgetProtocolVersions) ||
          info.budgetProtocolVersions[0] !== 1
        ) {
          throw new Error(`unexpected version --json from host archive: ${JSON.stringify(info)}`);
        }
        const human = run(binary, ["version"]).stdout.trim();
        if (human !== `picolsp ${version} (PICO-8 0.2.7)`) {
          throw new Error(`unexpected human version output: ${human}`);
        }
        console.log(`host binary ok: ${asset} reports ${human}`);
      } finally {
        fs.rmSync(tmp, { recursive: true, force: true });
      }
    }
  }
}

try {
  const opts = parseArgs(process.argv.slice(2));
  verify(opts.version, opts.dist);
  console.log(`All release assets verified for version ${opts.version}.`);
} catch (err) {
  console.error(`release asset verification failed: ${err instanceof Error ? err.message : String(err)}`);
  process.exit(1);
}
