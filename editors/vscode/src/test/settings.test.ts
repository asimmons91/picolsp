import * as fs from "node:fs";
import * as path from "node:path";
import { describe, expect, it } from "vitest";

import {
  compareVersions,
  defaultConfig,
  evaluateServerCompatibility,
  highestCommonProtocolVersion,
  mapServerSettings,
  MIN_SERVER_VERSION,
  normalizeConfig,
  parseSemver,
  explicitConfigValue,
  readServerSettingsOverrides,
  readSettingsFromGetter,
  SUPPORTED_BUDGET_PROTOCOL_VERSIONS,
  versionAtLeast,
} from "../settings";

describe("settings mapping", () => {
  it("declares client lifecycle settings window-scoped and server settings resource-scoped", () => {
    const manifestPath = path.resolve(__dirname, "../../package.json");
    const manifest = JSON.parse(fs.readFileSync(manifestPath, "utf8")) as {
      contributes: { configuration: { properties: Record<string, { scope?: string }> } };
    };
    const properties = manifest.contributes.configuration.properties;
    expect(properties["picolsp.binaryPath"].scope).toBe("window");
    expect(properties["picolsp.files.attachToLua"].scope).toBe("window");
    expect(properties["picolsp.experimental.budgetNotifications"].scope).toBe("window");
    expect(properties["picolsp.trace.server"].scope).toBe("window");
    expect(properties["picolsp.budget.warningThreshold"].scope).toBe("resource");
    expect(properties["picolsp.formatter.quoteStyle"].scope).toBe("resource");
    expect(properties["picolsp.files.standaloneLuaGlobs"].scope).toBe("resource");
  });

  it("maps flattened picolsp.* settings to server section and omits extension-only keys", () => {
    const flat: Record<string, unknown> = {
      binaryPath: "/opt/picolsp",
      "files.standaloneLuaGlobs": ["*.lua"],
      "files.attachToLua": false,
      "workspace.exclude": ["vendor/**"],
      metaFiles: ["meta/*.lua"],
      "budget.warningThreshold": 80,
      "budget.warnings": false,
      "budget.codeLens": false,
      "diagnostics.severities": { "token-limit": "warning", bogus: "skipped" },
      "inlayHints.types": false,
      "inlayHints.parameterNames": false,
      "formatter.columnWidth": 100,
      "formatter.lineEndings": "unix",
      "formatter.quoteStyle": "forceSingle",
      "formatter.callParentheses": "input",
      "formatter.spaceAfterFunctionNames": "definitions",
      "formatter.blockNewlineGaps": "preserve",
      "formatter.collapseSimpleStatement": "functionOnly",
      "formatter.sortRequires": true,
      "lint.preset": "strict",
      "lint.options": { "empty-if": { "commentsCount": true } },
      "experimental.budgetNotifications": false,
      "trace.server": "verbose",
    };
    const config = readSettingsFromGetter((key, def) =>
      Object.prototype.hasOwnProperty.call(flat, key) ? flat[key] : def,
    );
    expect(config.binaryPath).toBe("/opt/picolsp");
    expect(config.attachToLua).toBe(false);
    expect(config.trace).toBe("verbose");
    expect(config.server).toEqual({
      files: { standaloneLuaGlobs: ["*.lua"] },
      workspace: { exclude: ["vendor/**"] },
      metaFiles: ["meta/*.lua"],
      budget: { warningThreshold: 80, warnings: false, codeLens: false },
      diagnostics: { severities: { "token-limit": "warning" } },
      inlayHints: { types: false, parameterNames: false },
      formatter: {
        columnWidth: 100,
        lineEndings: "unix",
        quoteStyle: "forceSingle",
        callParentheses: "input",
        spaceAfterFunctionNames: "definitions",
        blockNewlineGaps: "preserve",
        collapseSimpleStatement: "functionOnly",
        sortRequires: true,
      },
      lint: { preset: "strict", options: { "empty-if": { commentsCount: true } } },
      experimental: { budgetNotifications: false },
    });
    const mapped = mapServerSettings(config);
    expect(mapped).toEqual(config.server);
    expect("binaryPath" in (mapped as object)).toBe(false);
    expect("attachToLua" in (mapped.files as object)).toBe(false);
    expect("trace" in (mapped as object)).toBe(false);
  });


  it("sends only explicitly configured server overrides to preserve .picolsp.json precedence", () => {
    const values: Record<string, Record<string, unknown>> = {
      "files.standaloneLuaGlobs": {
        defaultValue: [],
        workspaceFolderValue: ["sub/*.lua"],
        workspaceValue: ["other/*.lua"],
        globalValue: ["global/*.lua"],
      },
      "budget.warningThreshold": { defaultValue: 90, workspaceValue: 80 },
      "budget.warnings": { defaultValue: true, workspaceValue: true },
      "diagnostics.severities": {
        defaultValue: {},
        globalValue: { deprecated: "warning", bogus: "nope" },
      },
      "formatter.columnWidth": { defaultValue: 80, workspaceValue: 120 },
      "formatter.quoteStyle": { defaultValue: "autoPreferDouble", workspaceValue: "forceDouble" },
      "formatter.sortRequires": { defaultValue: false, workspaceValue: true },
      "formatter.lineEndings": { defaultValue: "preserve" },
      "lint.preset": { defaultValue: "recommended", workspaceValue: "strict" },
      "lint.options": { defaultValue: {}, workspaceValue: { "unused-local": { ignorePattern: "^unused" } } },
      "experimental.budgetNotifications": { defaultValue: true, workspaceValue: false },
      "binaryPath": { defaultValue: "", workspaceValue: "/opt/picolsp" },
      "files.attachToLua": { defaultValue: true, workspaceValue: false },
      "trace.server": { defaultValue: "off", workspaceValue: "verbose" },
      "inlayHints.types": { defaultValue: true },
    };
    expect(explicitConfigValue(undefined)).toBeUndefined();
    expect(explicitConfigValue({ defaultValue: 90 })).toBeUndefined();
    expect(
      explicitConfigValue({ defaultValue: 90, globalValue: 70, workspaceValue: 80 }),
    ).toBe(80);
    const overrides = readServerSettingsOverrides((key) => values[key]);
    expect(overrides).toEqual({
      files: { standaloneLuaGlobs: ["sub/*.lua"] },
      budget: { warningThreshold: 80, warnings: true },
      diagnostics: { severities: { deprecated: "warning" } },
      formatter: { columnWidth: 120, quoteStyle: "forceDouble", sortRequires: true },
      lint: { preset: "strict", options: { "unused-local": { ignorePattern: "^unused" } } },
      experimental: { budgetNotifications: false },
    });
    expect(overrides).not.toHaveProperty("binaryPath");
    expect(overrides).not.toHaveProperty("trace");
    expect(overrides.files).not.toHaveProperty("attachToLua");
    expect(overrides).not.toHaveProperty("inlayHints");
    expect(readServerSettingsOverrides(() => ({ defaultValue: 1 }))).toEqual({});
  });

  it("falls back to defaults for missing or invalid values", () => {
    const defaults = defaultConfig();
    expect(defaults.server.budget.warningThreshold).toBe(90);
    expect(defaults.server.formatter).toEqual({
      columnWidth: 80,
      lineEndings: "preserve",
      quoteStyle: "autoPreferDouble",
      callParentheses: "none",
      spaceAfterFunctionNames: "never",
      blockNewlineGaps: "never",
      collapseSimpleStatement: "never",
      sortRequires: false,
    });
    expect(defaults.server.lint).toEqual({ preset: "recommended", options: {} });
    expect(defaults.server.experimental.budgetNotifications).toBe(true);
    const bad = normalizeConfig({
      binaryPath: 42,
      files: { standaloneLuaGlobs: "nope", attachToLua: "yes" },
      workspace: { exclude: [1, "ok"] },
      metaFiles: [true, "m.lua"],
      budget: { warningThreshold: 0, warnings: "no", codeLens: 1 },
      diagnostics: { severities: [] },
      inlayHints: { types: null, parameterNames: "no" },
      lint: { preset: "bogus", options: "bad" },
      formatter: {
        columnWidth: 1001,
        lineEndings: "crlf",
        quoteStyle: "double",
        callParentheses: "sometimes",
        spaceAfterFunctionNames: "yes",
        blockNewlineGaps: "keep",
        collapseSimpleStatement: "all",
        sortRequires: "yes",
      },
      experimental: { budgetNotifications: "false" },
      trace: { server: "loud" },
    });
    expect(bad.binaryPath).toBe("");
    expect(bad.attachToLua).toBe(true);
    expect(bad.trace).toBe("off");
    expect(bad.server.files.standaloneLuaGlobs).toEqual([]);
    expect(bad.server.workspace.exclude).toEqual(["ok"]);
    expect(bad.server.metaFiles).toEqual(["m.lua"]);
    expect(bad.server.budget).toEqual({
      warningThreshold: 90,
      warnings: true,
      codeLens: true,
    });
    expect(bad.server.diagnostics.severities).toEqual({});
    expect(bad.server.inlayHints).toEqual({ types: true, parameterNames: true });
    expect(bad.server.formatter).toEqual(defaultConfig().server.formatter);
    expect(bad.server.lint).toEqual({ preset: "recommended", options: {} });
    expect(bad.server.experimental.budgetNotifications).toBe(true);
    expect(normalizeConfig({ budget: { warningThreshold: 101 } }).server.budget.warningThreshold).toBe(90);
    expect(normalizeConfig({ budget: { warningThreshold: 1 } }).server.budget.warningThreshold).toBe(1);
    expect(normalizeConfig({ budget: { warningThreshold: 100 } }).server.budget.warningThreshold).toBe(100);
  });
});

describe("version checks", () => {
  it("parses and compares SemVer values", () => {
    expect(parseSemver("0.5.0")).toEqual({ major: 0, minor: 5, patch: 0, prerelease: undefined });
    expect(parseSemver("v1.2.3-rc.1+build")).toEqual({
      major: 1,
      minor: 2,
      patch: 3,
      prerelease: ["rc", "1"],
    });
    expect(parseSemver("dev")).toBeUndefined();
    expect(parseSemver("1.2")).toBeUndefined();
    expect(parseSemver("1.2.3.4")).toBeUndefined();
    expect(compareVersions("0.5.0", "0.5.0")).toBe(0);
    expect(compareVersions("0.10.0", "0.9.0")).toBe(1);
    expect(compareVersions("0.5.0-rc.1", "0.5.0")).toBe(-1);
    expect(compareVersions("0.5.0-rc.1", "0.5.0-rc.2")).toBe(-1);
    expect(compareVersions("bad", "1.0.0")).toBeUndefined();
    expect(versionAtLeast("0.5.0", MIN_SERVER_VERSION)).toBe(true);
    expect(versionAtLeast("0.6.0", MIN_SERVER_VERSION)).toBe(true);
    expect(versionAtLeast("0.4.9", MIN_SERVER_VERSION)).toBe(false);
    expect(versionAtLeast("dev", MIN_SERVER_VERSION)).toBeUndefined();
    expect(
      highestCommonProtocolVersion(SUPPORTED_BUDGET_PROTOCOL_VERSIONS, [2, 1]),
    ).toBe(1);
    expect(highestCommonProtocolVersion([1], [2])).toBeUndefined();
  });

  it("evaluates server compatibility with clear notifications", () => {
    const config = defaultConfig();
    const notifications: Array<{ level: string; message: string }> = [];
    const notify = (level: "warning" | "error", message: string) =>
      notifications.push({ level, message });

    let result = evaluateServerCompatibility(
      {
        serverInfo: { name: "picolsp", version: "0.5.0" },
        capabilities: { experimental: { picolsp: { budget: { versions: [1] } } } },
      },
      config,
      notify,
    );
    expect(result).toMatchObject({
      serverVersion: "0.5.0",
      customEnabled: true,
      protocolVersion: 1,
      reason: "negotiated",
    });
    expect(notifications).toHaveLength(0);

    result = evaluateServerCompatibility(
      {
        serverInfo: { version: "0.6.0" },
        capabilities: { experimental: { picolsp: { budget: { versions: [1, 2] } } } },
      },
      config,
      notify,
    );
    expect(result.customEnabled).toBe(true);
    expect(result.protocolVersion).toBe(1);

    notifications.length = 0;
    result = evaluateServerCompatibility(
      {
        serverInfo: { version: "0.4.0" },
        capabilities: { experimental: { picolsp: { budget: { versions: [1] } } } },
      },
      config,
      notify,
    );
    expect(result).toMatchObject({ customEnabled: false, reason: "server-too-old" });
    expect(notifications[0].level).toBe("error");
    expect(notifications[0].message).toContain("0.4.0");
    expect(notifications[0].message).toContain("0.5.0");
    expect(notifications[0].message).toContain("VS Code extension 0.5.0");
    expect(notifications[0].message).toContain("standard LSP features remain available");

    notifications.length = 0;
    result = evaluateServerCompatibility(
      {
        serverInfo: { version: "0.5.0" },
        capabilities: { experimental: { picolsp: { budget: { versions: [2] } } } },
      },
      config,
      notify,
    );
    expect(result).toMatchObject({ customEnabled: false, reason: "no-common-protocol" });
    expect(notifications[0].level).toBe("error");
    expect(notifications[0].message).toContain("no common budget protocol version");
    expect(notifications[0].message).toContain("0.5.0");
    expect(notifications[0].message).toContain("standard LSP features remain available");

    notifications.length = 0;
    result = evaluateServerCompatibility(
      {
        serverInfo: { version: "dev" },
        capabilities: { experimental: { picolsp: { budget: { versions: [1] } } } },
      },
      config,
      notify,
    );
    expect(result).toMatchObject({
      customEnabled: true,
      protocolVersion: 1,
      reason: "unparseable-version-negotiated",
    });
    expect(notifications[0].level).toBe("warning");
    expect(notifications[0].message).toContain("could not determine server version");

    notifications.length = 0;
    result = evaluateServerCompatibility(
      {
        serverInfo: { version: "0.5.0" },
        capabilities: {},
      },
      config,
      notify,
    );
    expect(result).toMatchObject({ customEnabled: false, reason: "not-advertised" });
    expect(notifications).toHaveLength(0);

    notifications.length = 0;
    const disabled = normalizeConfig({
      experimental: { budgetNotifications: false },
    });
    result = evaluateServerCompatibility(
      {
        serverInfo: { version: "0.5.0" },
        capabilities: { experimental: { picolsp: { budget: { versions: [2] } } } },
      },
      disabled,
      notify,
    );
    expect(result).toMatchObject({ customEnabled: false, reason: "config-disabled" });
    expect(notifications).toHaveLength(0);
  });
});
