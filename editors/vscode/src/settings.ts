export const EXTENSION_VERSION = "0.4.0";
export const MIN_SERVER_VERSION = "0.4.0";
export const PINNED_SERVER_VERSION = "0.4.0";
export const SUPPORTED_BUDGET_PROTOCOL_VERSIONS = [1];
export const TARGET_PICO8_VERSION = "0.2.7";
export const DEFAULT_WARNING_THRESHOLD = 90;

export type ServerSeverity = "error" | "warning" | "information" | "hint" | "off";

export interface PicoLspServerSettings {
  files: { standaloneLuaGlobs: string[] };
  workspace: { exclude: string[] };
  metaFiles: string[];
  budget: { warningThreshold: number; warnings: boolean; codeLens: boolean };
  diagnostics: { severities: Record<string, ServerSeverity> };
  inlayHints: { types: boolean; parameterNames: boolean };
  experimental: { budgetNotifications: boolean };
}

export type TraceLevel = "off" | "messages" | "verbose";

export interface NormalizedExtensionConfig {
  binaryPath: string;
  attachToLua: boolean;
  trace: TraceLevel;
  server: PicoLspServerSettings;
}

export interface RawPicoLspConfig {
  binaryPath?: unknown;
  files?: { standaloneLuaGlobs?: unknown; attachToLua?: unknown };
  workspace?: { exclude?: unknown };
  metaFiles?: unknown;
  budget?: { warningThreshold?: unknown; warnings?: unknown; codeLens?: unknown };
  diagnostics?: { severities?: unknown };
  inlayHints?: { types?: unknown; parameterNames?: unknown };
  experimental?: { budgetNotifications?: unknown };
  trace?: { server?: unknown };
}

function stringArray(value: unknown, fallback: string[]): string[] {
  if (!Array.isArray(value)) {
    return [...fallback];
  }
  const out: string[] = [];
  for (const item of value) {
    if (typeof item === "string") {
      out.push(item);
    }
  }
  return out;
}

function boolValue(value: unknown, fallback: boolean): boolean {
  return typeof value === "boolean" ? value : fallback;
}

function thresholdValue(value: unknown): number {
  if (typeof value === "number" && Number.isInteger(value) && value >= 1 && value <= 100) {
    return value;
  }
  return DEFAULT_WARNING_THRESHOLD;
}

const validSeverities = new Set<string>(["error", "warning", "information", "hint", "off"]);

function severitiesValue(value: unknown): Record<string, ServerSeverity> {
  const out: Record<string, ServerSeverity> = {};
  if (!value || typeof value !== "object" || Array.isArray(value)) {
    return out;
  }
  for (const [key, raw] of Object.entries(value as Record<string, unknown>)) {
    if (typeof raw === "string" && validSeverities.has(raw)) {
      out[key] = raw as ServerSeverity;
    }
  }
  return out;
}

function traceValue(value: unknown): TraceLevel {
  return value === "messages" || value === "verbose" || value === "off" ? value : "off";
}

export function defaultConfig(): NormalizedExtensionConfig {
  return {
    binaryPath: "",
    attachToLua: true,
    trace: "off",
    server: {
      files: { standaloneLuaGlobs: [] },
      workspace: { exclude: [] },
      metaFiles: [],
      budget: { warningThreshold: DEFAULT_WARNING_THRESHOLD, warnings: true, codeLens: true },
      diagnostics: { severities: {} },
      inlayHints: { types: true, parameterNames: true },
      experimental: { budgetNotifications: true },
    },
  };
}

/** Read settings through a flat `picolsp.<key>` getter (as VS Code exposes them). */
export function readSettingsFromGetter(
  get: (key: string, defaultValue?: unknown) => unknown,
): NormalizedExtensionConfig {
  return normalizeConfig({
    binaryPath: get("binaryPath", ""),
    files: {
      standaloneLuaGlobs: get("files.standaloneLuaGlobs", []),
      attachToLua: get("files.attachToLua", true),
    },
    workspace: { exclude: get("workspace.exclude", []) },
    metaFiles: get("metaFiles", []),
    budget: {
      warningThreshold: get("budget.warningThreshold", DEFAULT_WARNING_THRESHOLD),
      warnings: get("budget.warnings", true),
      codeLens: get("budget.codeLens", true),
    },
    diagnostics: { severities: get("diagnostics.severities", {}) },
    inlayHints: {
      types: get("inlayHints.types", true),
      parameterNames: get("inlayHints.parameterNames", true),
    },
    experimental: { budgetNotifications: get("experimental.budgetNotifications", true) },
    trace: { server: get("trace.server", "off") },
  });
}

export function normalizeConfig(raw: RawPicoLspConfig | undefined): NormalizedExtensionConfig {
  raw = raw ?? {};
  const binaryPath = typeof raw.binaryPath === "string" ? raw.binaryPath : "";
  const files = raw.files ?? {};
  const workspace = raw.workspace ?? {};
  const budget = raw.budget ?? {};
  const diagnostics = raw.diagnostics ?? {};
  const inlay = raw.inlayHints ?? {};
  const experimental = raw.experimental ?? {};
  const trace = raw.trace ?? {};
  return {
    binaryPath,
    attachToLua: boolValue(files.attachToLua, true),
    trace: traceValue(trace.server),
    server: {
      files: { standaloneLuaGlobs: stringArray(files.standaloneLuaGlobs, []) },
      workspace: { exclude: stringArray(workspace.exclude, []) },
      metaFiles: stringArray(raw.metaFiles, []),
      budget: {
        warningThreshold: thresholdValue(budget.warningThreshold),
        warnings: boolValue(budget.warnings, true),
        codeLens: boolValue(budget.codeLens, true),
      },
      diagnostics: { severities: severitiesValue(diagnostics.severities) },
      inlayHints: {
        types: boolValue(inlay.types, true),
        parameterNames: boolValue(inlay.parameterNames, true),
      },
      experimental: {
        budgetNotifications: boolValue(experimental.budgetNotifications, true),
      },
    },
  };
}

/** Map flattened picolsp.* settings to the server `picolsp` config section.
 * Extension-only keys (binaryPath, files.attachToLua, trace.server) are omitted.
 */
export function mapServerSettings(raw: RawPicoLspConfig | NormalizedExtensionConfig): PicoLspServerSettings {
  if ("server" in raw && raw.server && typeof raw.server === "object") {
    const normalized = raw as NormalizedExtensionConfig;
    return {
      files: { ...normalized.server.files },
      workspace: { ...normalized.server.workspace },
      metaFiles: [...normalized.server.metaFiles],
      budget: { ...normalized.server.budget },
      diagnostics: { severities: { ...normalized.server.diagnostics.severities } },
      inlayHints: { ...normalized.server.inlayHints },
      experimental: { ...normalized.server.experimental },
    };
  }
  return normalizeConfig(raw as RawPicoLspConfig).server;
}


export interface ServerSettingsOverrides {
  files?: { standaloneLuaGlobs?: string[] };
  workspace?: { exclude?: string[] };
  metaFiles?: string[];
  budget?: { warningThreshold?: number; warnings?: boolean; codeLens?: boolean };
  diagnostics?: { severities?: Record<string, ServerSeverity> };
  inlayHints?: { types?: boolean; parameterNames?: boolean };
  experimental?: { budgetNotifications?: boolean };
}

export interface ConfigInspection {
  defaultValue?: unknown;
  globalValue?: unknown;
  workspaceValue?: unknown;
  workspaceFolderValue?: unknown;
}

/** Pick the highest-precedence explicitly configured value, ignoring defaults. */
export function explicitConfigValue(info: ConfigInspection | undefined): unknown {
  if (!info) {
    return undefined;
  }
  for (const value of [info.workspaceFolderValue, info.workspaceValue, info.globalValue]) {
    if (value !== undefined) {
      return value;
    }
  }
  return undefined;
}

/**
 * Build a partial server settings layer containing only keys explicitly set in
 * VS Code configuration. Leaving keys out lets `.picolsp.json` values apply
 * under the server's defaults < file < editor-settings precedence; explicitly
 * set values (including values equal to the manifest default) override it.
 */
export function readServerSettingsOverrides(
  inspect: (key: string) => ConfigInspection | undefined,
): ServerSettingsOverrides {
  const out: ServerSettingsOverrides = {};
  const explicit = (key: string): unknown => explicitConfigValue(inspect(key));

  const globs = explicit("files.standaloneLuaGlobs");
  if (globs !== undefined) {
    out.files = { standaloneLuaGlobs: stringArray(globs, []) };
  }
  const exclude = explicit("workspace.exclude");
  if (exclude !== undefined) {
    out.workspace = { exclude: stringArray(exclude, []) };
  }
  const metaFiles = explicit("metaFiles");
  if (metaFiles !== undefined) {
    out.metaFiles = stringArray(metaFiles, []);
  }
  const budget: NonNullable<ServerSettingsOverrides["budget"]> = {};
  const warningThreshold = explicit("budget.warningThreshold");
  if (warningThreshold !== undefined) {
    budget.warningThreshold = thresholdValue(warningThreshold);
  }
  const warnings = explicit("budget.warnings");
  if (warnings !== undefined) {
    budget.warnings = boolValue(warnings, true);
  }
  const codeLens = explicit("budget.codeLens");
  if (codeLens !== undefined) {
    budget.codeLens = boolValue(codeLens, true);
  }
  if (Object.keys(budget).length > 0) {
    out.budget = budget;
  }
  const severities = explicit("diagnostics.severities");
  if (severities !== undefined) {
    out.diagnostics = { severities: severitiesValue(severities) };
  }
  const inlayHints: NonNullable<ServerSettingsOverrides["inlayHints"]> = {};
  const inlayTypes = explicit("inlayHints.types");
  if (inlayTypes !== undefined) {
    inlayHints.types = boolValue(inlayTypes, true);
  }
  const parameterNames = explicit("inlayHints.parameterNames");
  if (parameterNames !== undefined) {
    inlayHints.parameterNames = boolValue(parameterNames, true);
  }
  if (Object.keys(inlayHints).length > 0) {
    out.inlayHints = inlayHints;
  }
  const budgetNotifications = explicit("experimental.budgetNotifications");
  if (budgetNotifications !== undefined) {
    out.experimental = { budgetNotifications: boolValue(budgetNotifications, true) };
  }
  return out;
}

export function budgetProtocolEnabled(config: NormalizedExtensionConfig): boolean {
  return config.server.experimental.budgetNotifications;
}

// --- SemVer helpers (shared behavior with the Neovim plugin) ---

export interface ParsedVersion {
  major: number;
  minor: number;
  patch: number;
  prerelease?: string[];
}

export function parseSemver(raw: unknown): ParsedVersion | undefined {
  if (typeof raw !== "string") {
    return undefined;
  }
  let value = raw.trim();
  if (value.startsWith("v")) {
    value = value.slice(1);
  }
  const match = /^(\d+)\.(\d+)\.(\d+)(.*)$/.exec(value);
  if (!match) {
    return undefined;
  }
  let prerelease: string[] | undefined;
  const rest = match[4];
  if (rest) {
    const preMatch = /^-([0-9A-Za-z.-]+)(?:\+[0-9A-Za-z.-]+)?$/.exec(rest);
    const buildOnly = /^\+[0-9A-Za-z.-]+$/.exec(rest);
    if (preMatch) {
      if (preMatch[1].split(".").some((part) => part === "")) {
        return undefined;
      }
      prerelease = preMatch[1].split(".");
    } else if (!buildOnly) {
      return undefined;
    }
  }
  return {
    major: Number(match[1]),
    minor: Number(match[2]),
    patch: Number(match[3]),
    prerelease,
  };
}

function comparePrerelease(a?: string[], b?: string[]): number {
  if (!a && !b) {
    return 0;
  }
  if (!a) {
    return 1;
  }
  if (!b) {
    return -1;
  }
  const max = Math.max(a.length, b.length);
  for (let i = 0; i < max; i++) {
    const x = a[i];
    const y = b[i];
    if (x === undefined) {
      return -1;
    }
    if (y === undefined) {
      return 1;
    }
    const xn = /^\d+$/.test(x) ? Number(x) : undefined;
    const yn = /^\d+$/.test(y) ? Number(y) : undefined;
    if (xn !== undefined && yn !== undefined) {
      if (xn !== yn) {
        return xn < yn ? -1 : 1;
      }
    } else if (xn !== undefined) {
      return -1;
    } else if (yn !== undefined) {
      return 1;
    } else if (x !== y) {
      return x < y ? -1 : 1;
    }
  }
  return 0;
}

export function compareVersions(a: unknown, b: unknown): number | undefined {
  const pa = typeof a === "object" && a !== null ? (a as ParsedVersion) : parseSemver(a);
  const pb = typeof b === "object" && b !== null ? (b as ParsedVersion) : parseSemver(b);
  if (!pa || !pb) {
    return undefined;
  }
  for (const key of ["major", "minor", "patch"] as const) {
    if (pa[key] !== pb[key]) {
      return pa[key] < pb[key] ? -1 : 1;
    }
  }
  return comparePrerelease(pa.prerelease, pb.prerelease);
}

export function versionAtLeast(version: unknown, minimum: unknown): boolean | undefined {
  const cmp = compareVersions(version, minimum);
  return cmp === undefined ? undefined : cmp >= 0;
}

export function highestCommonProtocolVersion(
  pluginVersions: readonly number[],
  serverVersions: readonly number[],
): number | undefined {
  let best: number | undefined;
  for (const cv of pluginVersions) {
    for (const sv of serverVersions) {
      if (typeof cv === "number" && typeof sv === "number" && cv === sv && (best === undefined || cv > best)) {
        best = cv;
      }
    }
  }
  return best;
}

export type CompatibilityNotificationLevel = "warning" | "error";

export interface CompatibilityResult {
  serverVersion?: string;
  budgetVersions: number[];
  customEnabled: boolean;
  protocolVersion?: number;
  reason:
    | "config-disabled"
    | "server-too-old"
    | "no-common-protocol"
    | "not-advertised"
    | "unparseable-version-negotiated"
    | "unparseable-version-no-protocol"
    | "negotiated";
}

export interface InitializeResultLike {
  serverInfo?: { name?: string; version?: string };
  capabilities?: {
    experimental?: {
      picolsp?: { budget?: { versions?: unknown } };
    };
  };
}

export function evaluateServerCompatibility(
  initResult: InitializeResultLike | undefined,
  config: NormalizedExtensionConfig,
  notify: (level: CompatibilityNotificationLevel, message: string) => void,
): CompatibilityResult {
  const rawVersion = initResult?.serverInfo?.version;
  const advertisedRaw = initResult?.capabilities?.experimental?.picolsp?.budget?.versions;
  const advertised = Array.isArray(advertisedRaw)
    ? advertisedRaw.filter((v): v is number => typeof v === "number")
    : undefined;
  const result: CompatibilityResult = {
    serverVersion: typeof rawVersion === "string" ? rawVersion : undefined,
    budgetVersions: advertised ?? [],
    customEnabled: false,
    reason: "not-advertised",
  };
  if (!budgetProtocolEnabled(config)) {
    result.reason = "config-disabled";
    return result;
  }
  const parsed = parseSemver(rawVersion);
  if (rawVersion === undefined || rawVersion === "" || parsed === undefined) {
    notify(
      "warning",
      `PicoLSP: could not determine server version (${String(rawVersion)}); proceeding cautiously. Extension ${EXTENSION_VERSION} requires server >= ${MIN_SERVER_VERSION}.`,
    );
    const common = highestCommonProtocolVersion(
      SUPPORTED_BUDGET_PROTOCOL_VERSIONS,
      advertised ?? [],
    );
    if (common !== undefined) {
      result.customEnabled = true;
      result.protocolVersion = common;
      result.reason = "unparseable-version-negotiated";
    } else {
      result.reason = "unparseable-version-no-protocol";
    }
    return result;
  }
  if (versionAtLeast(parsed, MIN_SERVER_VERSION) === false) {
    result.reason = "server-too-old";
    notify(
      "error",
      `PicoLSP: server version ${String(rawVersion)} is older than required minimum ${MIN_SERVER_VERSION} (VS Code extension ${EXTENSION_VERSION}). Upgrade the PicoLSP server (update the extension or replace the configured binaryPath). Custom budget features are disabled; standard LSP features remain available.`,
    );
    return result;
  }
  if (advertised === undefined) {
    result.reason = "not-advertised";
    return result;
  }
  const common = highestCommonProtocolVersion(SUPPORTED_BUDGET_PROTOCOL_VERSIONS, advertised);
  if (common === undefined) {
    result.reason = "no-common-protocol";
    notify(
      "error",
      `PicoLSP: no common budget protocol version (extension ${EXTENSION_VERSION} supports [${SUPPORTED_BUDGET_PROTOCOL_VERSIONS.join(",")}]; server ${String(rawVersion)} advertises [${advertised.join(",")}]; required server >= ${MIN_SERVER_VERSION}). Upgrade PicoLSP so extension and server versions match. Custom budget features are disabled; standard LSP features remain available.`,
    );
    return result;
  }
  result.customEnabled = true;
  result.protocolVersion = common;
  result.reason = "negotiated";
  return result;
}
