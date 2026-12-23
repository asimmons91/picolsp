import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { describe, expect, it } from "vitest";

import {
  BinaryResolutionError,
  bundledBinaryPath,
  inspectBinary,
  parseVersionInfo,
  resolveBinary,
} from "../binary";
import { makeExecutable } from "./helpers";

function tempDir(): string {
  return fs.mkdtempSync(path.join(os.tmpdir(), "picolsp-binary-"));
}

describe("binary resolution", () => {
  it("maps platforms to bundled targets", () => {
    const root = "/ext";
    expect(bundledBinaryPath(root, "linux", "x64")).toBe(path.join(root, "bin", "linux-x64", "picolsp"));
    expect(bundledBinaryPath(root, "linux", "arm64")).toBe(path.join(root, "bin", "linux-arm64", "picolsp"));
    expect(bundledBinaryPath(root, "darwin", "arm64")).toBe(path.join(root, "bin", "darwin-arm64", "picolsp"));
    expect(bundledBinaryPath(root, "win32", "x64")).toBe(path.join(root, "bin", "win32-x64", "picolsp.exe"));
    expect(bundledBinaryPath(root, "win32", "arm64")).toBe(path.join(root, "bin", "win32-arm64", "picolsp.exe"));
    expect(bundledBinaryPath(root, "freebsd", "x64")).toBeUndefined();
    expect(bundledBinaryPath(root, "linux", "ia32")).toBeUndefined();
  });

  it("parses and validates version --json output", () => {
    expect(
      parseVersionInfo(
        '{"schemaVersion":1,"serverVersion":"0.4.0","pico8Version":"0.2.7","budgetProtocolVersions":[1]}\n',
      ),
    ).toEqual({
      schemaVersion: 1,
      serverVersion: "0.4.0",
      pico8Version: "0.2.7",
      budgetProtocolVersions: [1],
    });
    expect(() => parseVersionInfo("not json")).toThrow(/not valid JSON/);
    expect(() => parseVersionInfo("{}")).toThrow(/missing serverVersion/);
  });

  it("resolves override before bundled and reports version info", () => {
    const dir = tempDir();
    const override = path.join(dir, "custom-picolsp");
    makeExecutable(override);
    const resolution = resolveBinary(
      { binaryPath: override, extensionPath: dir, platform: "linux", arch: "x64" },
      {
        runVersionSync: () =>
          '{"schemaVersion":1,"serverVersion":"0.4.0","pico8Version":"0.2.7","budgetProtocolVersions":[1]}',
      },
    );
    expect(resolution.source).toBe("override");
    expect(resolution.path).toBe(override);
    expect(resolution.versionInfo?.serverVersion).toBe("0.4.0");
    expect(resolution.versionError).toBeUndefined();
  });

  it("rejects non-executable override and falls back to bundled when empty", () => {
    const dir = tempDir();
    expect(() =>
      resolveBinary({ binaryPath: path.join(dir, "missing"), extensionPath: dir, platform: "linux", arch: "x64" }),
    ).toThrow(BinaryResolutionError);
    const nonExec = path.join(dir, "plain");
    fs.writeFileSync(nonExec, "data");
    fs.chmodSync(nonExec, 0o644);
    expect(() =>
      resolveBinary({ binaryPath: nonExec, extensionPath: dir, platform: "linux", arch: "x64" }),
    ).toThrow(/not executable/);
    // Bundled binary path.
    const bundledDir = path.join(dir, "bin", "linux-x64");
    fs.mkdirSync(bundledDir, { recursive: true });
    const bundled = path.join(bundledDir, "picolsp");
    makeExecutable(bundled);
    const resolution = resolveBinary(
      { binaryPath: "", extensionPath: dir, platform: "linux", arch: "x64" },
      {
        runVersionSync: () =>
          '{"schemaVersion":1,"serverVersion":"0.4.0","pico8Version":"0.2.7","budgetProtocolVersions":[1]}',
      },
    );
    expect(resolution.source).toBe("bundled");
    expect(resolution.path).toBe(bundled);
  });

  it("errors with instructions for missing bundled binary or unsupported platform", () => {
    const dir = tempDir();
    expect(() =>
      resolveBinary({ binaryPath: "", extensionPath: dir, platform: "linux", arch: "x64" }),
    ).toThrow(/bundled PicoLSP server binary does not exist/);
    expect(() =>
      resolveBinary({ binaryPath: "", extensionPath: dir, platform: "freebsd", arch: "x64" }),
    ).toThrow(/Set picolsp.binaryPath/);
  });

  it("keeps startup possible when version inspection fails", () => {
    const dir = tempDir();
    const override = path.join(dir, "old-picolsp");
    makeExecutable(override);
    const resolution = resolveBinary(
      { binaryPath: override, extensionPath: dir, platform: "linux", arch: "x64" },
      {
        runVersionSync: () => {
          throw new Error("unknown flag --json");
        },
      },
    );
    expect(resolution.path).toBe(override);
    expect(resolution.versionInfo).toBeUndefined();
    expect(resolution.versionError).toContain("unknown flag --json");
  });

  it("inspects an executable binary with the real version command", () => {
    const dir = tempDir();
    const script = path.join(dir, "fake-picolsp");
    fs.writeFileSync(
      script,
      '#!/bin/sh\nprintf \'%s\\n\' \'{"schemaVersion":1,"serverVersion":"0.4.0","pico8Version":"0.2.7","budgetProtocolVersions":[1]}\'\n',
    );
    fs.chmodSync(script, 0o755);
    const info = inspectBinary(script);
    expect(info.serverVersion).toBe("0.4.0");
  });
});
