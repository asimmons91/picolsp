#!/usr/bin/env node
// Extension-host smoke test runner. Launches VS Code on an unpacked extension
// against the real locally built PicoLSP server.
import { spawnSync } from "node:child_process";
import * as fs from "node:fs";
import * as path from "node:path";
import { fileURLToPath } from "node:url";
import { runTests } from "@vscode/test-electron";

const here = path.dirname(fileURLToPath(import.meta.url));
const extensionRoot = path.resolve(here, "..", "..");
const repoRoot = path.resolve(extensionRoot, "..", "..");
const workDir = path.join(extensionRoot, ".vscode-test");

function run(command, args, options = {}) {
  const result = spawnSync(command, args, { encoding: "utf8", ...options });
  if (result.status !== 0) {
    throw new Error(
      `${command} ${args.join(" ")} failed (exit ${result.status})\n${result.stdout ?? ""}${result.stderr ?? ""}`,
    );
  }
  return result;
}

function wrapWithXvfb() {
  if (process.platform !== "linux" || process.env.DISPLAY || process.env.PICOLSP_XVFB_ACTIVE) {
    return false;
  }
  if (spawnSync("which", ["xvfb-run"]).status !== 0) {
    return false;
  }
  const result = spawnSync("xvfb-run", ["-a", process.execPath, fileURLToPath(import.meta.url), ...process.argv.slice(2)], {
    stdio: "inherit",
    env: { ...process.env, PICOLSP_XVFB_ACTIVE: "1" },
  });
  process.exit(result.status ?? 1);
}

async function main() {
  if (wrapWithXvfb()) {
    return;
  }
  fs.mkdirSync(workDir, { recursive: true });
  const serverPath = path.join(workDir, process.platform === "win32" ? "picolsp.exe" : "picolsp");
  const oldServerPath = path.join(workDir, process.platform === "win32" ? "picolsp-old.exe" : "picolsp-old");
  for (const [out, version] of [
    [serverPath, "0.4.0"],
    [oldServerPath, "0.3.0"],
  ]) {
    console.log(`building real PicoLSP server ${version} for extension-host smoke test`);
    run(
      "go",
      [
        "build",
        "-trimpath",
        "-ldflags",
        `-s -w -X github.com/asimmons91/picolsp/internal/version.Version=${version}`,
        "-o",
        out,
        "./cmd/picolsp",
      ],
      {
        cwd: repoRoot,
        env: { ...process.env, CGO_ENABLED: "0" },
      },
    );
  }

  const workspaceDir = path.join(workDir, "workspace");
  fs.rmSync(workspaceDir, { recursive: true, force: true });
  fs.mkdirSync(path.join(workspaceDir, ".vscode"), { recursive: true });
  fs.writeFileSync(
    path.join(workspaceDir, "game.p8"),
    "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nx=1\n#include lib.lua\n",
  );
  fs.writeFileSync(
    path.join(workspaceDir, "lib.lua"),
    "function helper()\n  return 1\nend\n",
  );
  fs.writeFileSync(path.join(workspaceDir, "lone.lua"), "q=2\n");
  fs.writeFileSync(
    path.join(workspaceDir, ".vscode", "settings.json"),
    JSON.stringify(
      {
        "picolsp.binaryPath": serverPath,
        "picolsp.budget.warningThreshold": 95,
        "picolsp.trace.server": "off",
        "editor.formatOnSave": true,
      },
      null,
      2,
    ) + "\n",
  );

  console.log("building extension bundle");
  run(process.execPath, [path.join(extensionRoot, "esbuild.mjs")], { cwd: extensionRoot });

  const systemCode =
    process.platform === "linux" && fs.existsSync("/usr/share/code/code")
      ? "/usr/share/code/code"
      : undefined;
  const options = {
    extensionDevelopmentPath: extensionRoot,
    extensionTestsPath: path.join(here, "suite.js"),
    launchArgs: [
      workspaceDir,
      "--disable-extensions",
      "--disable-workspace-trust",
      "--no-sandbox",
      "--disable-gpu",
      "--skip-welcome",
      "--skip-release-notes",
    ],
    extensionTestsEnv: {
      PICOLSP_TEST_SERVER: serverPath,
      PICOLSP_TEST_OLD_SERVER: oldServerPath,
      PICOLSP_TEST_WORKSPACE: workspaceDir,
      PICOLSP_TEST_RESULT: path.join(workDir, "smoke-result.txt"),
    },
  };
  if (systemCode) {
    options.vscodeExecutablePath = systemCode;
  }
  const resultFile = options.extensionTestsEnv.PICOLSP_TEST_RESULT;
  fs.rmSync(resultFile, { force: true });
  try {
    await runTests(options);
  } catch (err) {
    console.error(err);
    process.exit(1);
  }
  if (!fs.existsSync(resultFile) || !fs.readFileSync(resultFile, "utf8").includes("PICO_LSP_SMOKE_OK")) {
    console.error("extension-host smoke test did not record a successful result");
    process.exit(1);
  }
  console.log("extension-host smoke test passed");
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
