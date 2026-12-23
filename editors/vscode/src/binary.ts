import * as childProcess from "child_process";
import * as fs from "fs";
import * as path from "path";

export const SUPPORTED_TARGETS = [
  "win32-x64",
  "win32-arm64",
  "linux-x64",
  "linux-arm64",
  "darwin-x64",
  "darwin-arm64",
] as const;

export type VsCodeTarget = (typeof SUPPORTED_TARGETS)[number];

export interface BinaryVersionInfo {
  schemaVersion: number;
  serverVersion: string;
  pico8Version: string;
  budgetProtocolVersions: number[];
}

export interface BinaryResolution {
  path: string;
  source: "override" | "bundled";
  versionInfo?: BinaryVersionInfo;
  versionError?: string;
}

export class BinaryResolutionError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "BinaryResolutionError";
  }
}

export interface BinaryDeps {
  existsSync?: (p: string) => boolean;
  accessSync?: (p: string, mode?: number) => void;
  isWindows?: boolean;
  runVersionSync?: (binaryPath: string) => string;
}

function platformTargetName(platform: NodeJS.Platform, arch: string): string | undefined {
  const plat = platform === "win32" ? "win32" : platform === "linux" ? "linux" : platform === "darwin" ? "darwin" : undefined;
  const cpu = arch === "x64" || arch === "arm64" ? arch : undefined;
  if (!plat || !cpu) {
    return undefined;
  }
  const target = `${plat}-${cpu}`;
  return (SUPPORTED_TARGETS as readonly string[]).includes(target) ? target : undefined;
}

export function bundledBinaryPath(
  extensionPath: string,
  platform: NodeJS.Platform = process.platform,
  arch: string = process.arch,
): string | undefined {
  const target = platformTargetName(platform, arch);
  if (!target) {
    return undefined;
  }
  const name = platform === "win32" ? "picolsp.exe" : "picolsp";
  return path.join(extensionPath, "bin", target, name);
}

export function parseVersionInfo(raw: string): BinaryVersionInfo {
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw.trim());
  } catch (err) {
    throw new Error(`server version --json output is not valid JSON: ${String(err)}`);
  }
  if (!parsed || typeof parsed !== "object") {
    throw new Error("server version --json output must be a JSON object");
  }
  const obj = parsed as Record<string, unknown>;
  if (
    typeof obj.serverVersion !== "string" ||
    typeof obj.pico8Version !== "string" ||
    !Array.isArray(obj.budgetProtocolVersions)
  ) {
    throw new Error("server version --json output is missing serverVersion/pico8Version/budgetProtocolVersions");
  }
  return {
    schemaVersion: typeof obj.schemaVersion === "number" ? obj.schemaVersion : 1,
    serverVersion: obj.serverVersion,
    pico8Version: obj.pico8Version,
    budgetProtocolVersions: obj.budgetProtocolVersions.filter(
      (v): v is number => typeof v === "number",
    ),
  };
}

export function inspectBinary(binaryPath: string, deps: BinaryDeps = {}): BinaryVersionInfo {
  if (deps.runVersionSync) {
    return parseVersionInfo(deps.runVersionSync(binaryPath));
  }
  const result = childProcess.spawnSync(binaryPath, ["version", "--json"], {
    encoding: "utf8",
    timeout: 5000,
    windowsHide: true,
  });
  if (result.error) {
    throw new Error(`could not execute ${binaryPath}: ${result.error.message}`);
  }
  if (result.status !== 0) {
    const detail = result.stderr ? `: ${result.stderr.trim()}` : "";
    throw new Error(`could not read server version from ${binaryPath} (exit ${String(result.status)})${detail}`);
  }
  return parseVersionInfo(result.stdout ?? "");
}

function ensureExecutable(binaryPath: string, deps: BinaryDeps, label: string): void {
  const exists = deps.existsSync ?? fs.existsSync;
  const access = deps.accessSync ?? fs.accessSync;
  const isWindows = deps.isWindows ?? process.platform === "win32";
  if (!exists(binaryPath)) {
    throw new BinaryResolutionError(
      `${label} does not exist: ${binaryPath}. Install the PicoLSP extension package matching your platform, set picolsp.binaryPath to a PicoLSP server binary, or see the PicoLSP documentation for manual installation.`,
    );
  }
  try {
    access(binaryPath, isWindows ? fs.constants.F_OK : fs.constants.X_OK);
  } catch {
    throw new BinaryResolutionError(
      `${label} is not executable: ${binaryPath}. On Linux/macOS make it executable (chmod +x).`,
    );
  }
}

/**
 * Resolve the server binary: non-empty picolsp.binaryPath override, then the
 * bundled bin/<target>/binary, then a clear error. VS Code does not download
 * binaries at runtime.
 */
export function resolveBinary(
  options: {
    binaryPath?: string;
    extensionPath: string;
    platform?: NodeJS.Platform;
    arch?: string;
  },
  deps: BinaryDeps = {},
): BinaryResolution {
  const platform = options.platform ?? process.platform;
  const arch = options.arch ?? process.arch;
  const binaryPath = (options.binaryPath ?? "").trim();
  let resolved: BinaryResolution;
  if (binaryPath !== "") {
    ensureExecutable(binaryPath, deps, "picolsp.binaryPath");
    resolved = { path: binaryPath, source: "override" };
  } else {
    const bundled = bundledBinaryPath(options.extensionPath, platform, arch);
    if (!bundled) {
      throw new BinaryResolutionError(
        `Unsupported platform ${platform}-${arch} for the bundled PicoLSP server. Set picolsp.binaryPath to a PicoLSP server binary; see the PicoLSP documentation for supported targets.`,
      );
    }
    ensureExecutable(bundled, deps, "bundled PicoLSP server binary");
    resolved = { path: bundled, source: "bundled" };
  }
  try {
    resolved.versionInfo = inspectBinary(resolved.path, deps);
  } catch (err) {
    // Leave startup to the initialize-time compatibility check; record a
    // diagnostic message for logs and the version info command.
    resolved.versionError = err instanceof Error ? err.message : String(err);
  }
  return resolved;
}
