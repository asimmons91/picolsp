#!/usr/bin/env node
// Inspect packaged VSIXs for all six targets and verify bundled binaries.
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { fileURLToPath } from "node:url";
import { readZipEntries } from "../../../scripts/archive.mjs";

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

function takeValue(argv, index, flag) {
  const value = argv[index + 1];
  if (value === undefined || value === "" || value.startsWith("-")) {
    throw new Error(`missing value for ${flag}`);
  }
  return value;
}

function validateServerVersion(value) {
  const match = /^(\d+\.\d+\.\d+)(?:-([0-9A-Za-z.-]+))?(?:\+([0-9A-Za-z.-]+))?$/.exec(value);
  if (!match) {
    throw new Error(`invalid server version: ${value}`);
  }
  for (const part of [match[2], match[3]]) {
    if (part && (part.includes("..") || part.startsWith(".") || part.endsWith("."))) {
      throw new Error(`invalid server version: ${value}`);
    }
  }
}

function parseArgs(argv) {
  const opts = {
    outDir: path.join(extensionRoot, "artifacts"),
    targets: TARGETS.map((t) => t.vsce),
    serverVersion: version,
  };
  for (let i = 0; i < argv.length; i++) {
    switch (argv[i]) {
      case "--out-dir":
        opts.outDir = path.resolve(process.cwd(), takeValue(argv, i, argv[i]));
        i++;
        break;
      case "--targets": {
        const flag = argv[i];
        const value = takeValue(argv, i, flag);
        i++;
        opts.targets = value.split(",").filter(Boolean);
        if (opts.targets.length === 0) {
          throw new Error(`missing value for ${flag}`);
        }
        break;
      }
      case "--server-version":
        opts.serverVersion = takeValue(argv, i, argv[i]);
        i++;
        break;
      case "--help":
        console.log("usage: node scripts/verify-packages.mjs [--out-dir artifacts] [--targets a,b] [--server-version ver]");
        process.exit(0);
        break;
      default:
        throw new Error(`unknown option: ${argv[i]}`);
    }
  }
  validateServerVersion(opts.serverVersion);
  for (const target of opts.targets) {
    if (!TARGETS.some((t) => t.vsce === target)) {
      throw new Error(`unsupported target: ${target}`);
    }
  }
  return opts;
}

function run(command, args, options = {}) {
  const result = spawnSync(command, args, { encoding: "utf8", maxBuffer: 256 * 1024 * 1024, ...options });
  if (result.error) {
    throw new Error(`${command} ${args.join(" ")} failed: ${result.error.message}`);
  }
  if (result.status !== 0) {
    throw new Error(`${command} ${args.join(" ")} failed (exit ${result.status})\n${result.stderr ?? ""}`);
  }
  return result;
}

function hostTarget() {
  const plat = process.platform === "win32" ? "win32" : process.platform === "linux" ? "linux" : process.platform === "darwin" ? "darwin" : undefined;
  const arch = process.arch === "x64" ? "x64" : process.arch === "arm64" ? "arm64" : undefined;
  return plat && arch ? `${plat}-${arch}` : undefined;
}

function sha256(data) {
  return createHash("sha256").update(data).digest("hex");
}

function checkBinaryTarget(data, target, label) {
  if (target.goos === "linux") {
    if (!(data.length >= 64 && data[0] === 0x7f && data[1] === 0x45 && data[2] === 0x4c && data[3] === 0x46)) {
      throw new Error(`${label}: expected ELF binary for linux`);
    }
    const elfClass = data[4];
    const littleEndian = data[5] === 1;
    if (elfClass !== 2) {
      throw new Error(`${label}: expected 64-bit ELF for ${target.vsce}`);
    }
    const machine = littleEndian ? data.readUInt16LE(18) : data.readUInt16BE(18);
    const expected = target.goarch === "amd64" ? 62 : 183;
    if (machine !== expected) {
      throw new Error(
        `${label}: ELF machine ${machine} does not match ${target.goarch} (expected ${expected})`,
      );
    }
  } else if (target.goos === "windows") {
    if (!(data.length >= 0x40 && data[0] === 0x4d && data[1] === 0x5a)) {
      throw new Error(`${label}: expected PE/MZ binary for windows`);
    }
    const peOffset = data.readUInt32LE(0x3c);
    if (
      peOffset + 6 > data.length ||
      data.subarray(peOffset, peOffset + 4).toString("latin1") !== "PE\0\0"
    ) {
      throw new Error(`${label}: invalid PE header for windows`);
    }
    const machine = data.readUInt16LE(peOffset + 4);
    const expected = target.goarch === "amd64" ? 0x8664 : 0xaa64;
    if (machine !== expected) {
      throw new Error(
        `${label}: PE machine 0x${machine.toString(16)} does not match ${target.goarch} (expected 0x${expected.toString(16)})`,
      );
    }
  } else if (target.goos === "darwin") {
    if (data.length < 8) {
      throw new Error(`${label}: truncated Mach-O binary for darwin`);
    }
    const magicLE = data.readUInt32LE(0);
    const magicBE = data.readUInt32BE(0);
    const expected = target.goarch === "amd64" ? 0x01000007 : 0x0100000c;
    let littleEndian;
    let fatLittleEndian;
    if (magicLE === 0xfeedfacf || magicLE === 0xfeedface) {
      littleEndian = true;
    } else if (magicBE === 0xfeedfacf || magicBE === 0xfeedface) {
      littleEndian = false;
    } else if (magicBE === 0xcafebabe) {
      fatLittleEndian = false;
    } else if (magicLE === 0xcafebabe) {
      fatLittleEndian = true;
    } else {
      const hex = data.subarray(0, 4).toString("hex");
      throw new Error(`${label}: expected Mach-O binary for darwin (got ${hex})`);
    }
    if (fatLittleEndian !== undefined) {
      const count = fatLittleEndian ? data.readUInt32LE(4) : data.readUInt32BE(4);
      if (count <= 0 || count > 64 || data.length < 8 + count * 20) {
        throw new Error(`${label}: corrupt fat Mach-O header for darwin`);
      }
      let found = false;
      for (let i = 0; i < count; i++) {
        const offset = 8 + i * 20;
        const cpuType = fatLittleEndian
          ? data.readUInt32LE(offset)
          : data.readUInt32BE(offset);
        if (cpuType === expected) {
          found = true;
          break;
        }
      }
      if (!found) {
        throw new Error(`${label}: fat Mach-O does not contain ${target.goarch}`);
      }
    } else {
      const cpuType = littleEndian ? data.readUInt32LE(4) : data.readUInt32BE(4);
      if (cpuType !== expected) {
        throw new Error(
          `${label}: Mach-O CPU type 0x${cpuType.toString(16)} does not match ${target.goarch}`,
        );
      }
    }
  }
}

function verifyTarget(target, vsixPath, expectedVersion) {
  if (!fs.existsSync(vsixPath)) {
    throw new Error(`missing VSIX ${vsixPath}`);
  }
  const entries = readZipEntries(vsixPath);
  const names = entries.map((entry) => entry.name);
  const lowerListed = new Set(names.map((name) => name.toLowerCase()));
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
      : names.includes(name);
    if (!present) {
      throw new Error(`${path.basename(vsixPath)} missing ${name}`);
    }
  }
  const exeName = target.goos === "windows" ? "picolsp.exe" : "picolsp";
  const expectedBinary = `extension/bin/${target.vsce}/${exeName}`;
  const binaryEntry = entries.find((entry) => entry.name === expectedBinary);
  if (!binaryEntry) {
    throw new Error(`${path.basename(vsixPath)} missing ${expectedBinary}`);
  }
  const binEntries = entries.filter(
    (entry) => !entry.isDirectory && entry.name.startsWith("extension/bin/"),
  );
  if (binEntries.length !== 1) {
    throw new Error(
      `${path.basename(vsixPath)} must contain exactly one bundled binary, got ${binEntries.map((entry) => entry.name).join(", ")}`,
    );
  }
  if (target.goos !== "windows" && (binaryEntry.mode & 0o111) === 0) {
    throw new Error(
      `${path.basename(vsixPath)}: bundled ${exeName} is missing executable mode (got ${binaryEntry.mode.toString(8)})`,
    );
  }
  const data = binaryEntry.data;
  if (data.length < 1024 * 1024) {
    throw new Error(`${path.basename(vsixPath)}: bundled binary unexpectedly small (${data.length} bytes)`);
  }
  checkBinaryTarget(data, target, path.basename(vsixPath));
  const binaryHash = sha256(data);
  const sourceBinary = path.join(extensionRoot, "bin", target.vsce, exeName);
  if (fs.existsSync(sourceBinary)) {
    const sourceHash = sha256(fs.readFileSync(sourceBinary));
    if (binaryHash !== sourceHash) {
      throw new Error(
        `${path.basename(vsixPath)}: bundled binary hash ${binaryHash} does not match ${sourceBinary} (${sourceHash})`,
      );
    }
  }
  if (hostTarget() === target.vsce) {
    const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), `picolsp-verify-${target.vsce}-`));
    try {
      const local = path.join(tempDir, exeName);
      fs.writeFileSync(local, data);
      if (target.goos !== "windows") {
        fs.chmodSync(local, 0o755);
      }
      const version = JSON.parse(run(local, ["version", "--json"]).stdout);
      if (
        version.serverVersion !== expectedVersion ||
        version.pico8Version !== "0.2.7" ||
        !Array.isArray(version.budgetProtocolVersions) ||
        version.budgetProtocolVersions[0] !== 1
      ) {
        throw new Error(`${path.basename(vsixPath)}: unexpected bundled version JSON ${JSON.stringify(version)}`);
      }
    } finally {
      fs.rmSync(tempDir, { recursive: true, force: true });
    }
  }
  console.log(
    `verified ${path.basename(vsixPath)} (${target.vsce}, ${data.length} bytes, mode ${binaryEntry.mode.toString(8)}, sha256 ${binaryHash.slice(0, 12)})`,
  );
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
