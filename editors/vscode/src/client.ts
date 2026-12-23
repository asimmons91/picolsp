import * as vscode from "vscode";
import {
  LanguageClient,
  LanguageClientOptions,
  RevealOutputChannelOn,
  ServerOptions,
  State,
  Trace,
  TransportKind,
} from "vscode-languageclient/node";
import type { InitializeParams, InitializeResult } from "vscode-languageclient/node";

import { BinaryResolution, resolveBinary } from "./binary";
import {
  budgetProtocolEnabled,
  CompatibilityNotificationLevel,
  CompatibilityResult,
  evaluateServerCompatibility,
  EXTENSION_VERSION,
  MIN_SERVER_VERSION,
  NormalizedExtensionConfig,
  PINNED_SERVER_VERSION,
  readServerSettingsOverrides,
  readSettingsFromGetter,
  ServerSettingsOverrides,
  SUPPORTED_BUDGET_PROTOCOL_VERSIONS,
  TARGET_PICO8_VERSION,
} from "./settings";
import {
  BudgetSnapshot,
  GetBudgetResponse,
  SnapshotStore,
} from "./status";

export function readWorkspaceConfig(resource?: vscode.Uri): NormalizedExtensionConfig {
  const get = (key: string, defaultValue?: unknown): unknown =>
    vscode.workspace
      .getConfiguration(undefined, resource)
      .get(`picolsp.${key}`, defaultValue);
  return readSettingsFromGetter(get);
}

export function readWorkspaceServerOverrides(resource?: vscode.Uri): ServerSettingsOverrides {
  const config = vscode.workspace.getConfiguration(undefined, resource);
  return readServerSettingsOverrides((key) => config.inspect(`picolsp.${key}`));
}

class PicolspLanguageClient extends LanguageClient {
  constructor(
    id: string,
    name: string,
    serverOptions: ServerOptions,
    clientOptions: LanguageClientOptions,
    private readonly advertiseBudget: boolean,
  ) {
    super(id, name, serverOptions, clientOptions);
  }

  protected override fillInitializeParams(params: InitializeParams): void {
    super.fillInitializeParams(params);
    if (!this.advertiseBudget) {
      return;
    }
    const capabilities = params.capabilities as Record<string, unknown>;
    const experimental =
      capabilities.experimental && typeof capabilities.experimental === "object"
        ? (capabilities.experimental as Record<string, unknown>)
        : {};
    experimental.picolsp = {
      budget: {
        versions: [...SUPPORTED_BUDGET_PROTOCOL_VERSIONS],
        notifications: true,
      },
    };
    capabilities.experimental = experimental;
  }
}

async function workspaceHasPico8Markers(): Promise<boolean> {
  if (!vscode.workspace.workspaceFolders || vscode.workspace.workspaceFolders.length === 0) {
    return false;
  }
  try {
    const [carts, configs] = await Promise.all([
      vscode.workspace.findFiles("**/*.p8", "**/node_modules/**", 1),
      vscode.workspace.findFiles("**/.picolsp.json", "**/node_modules/**", 1),
    ]);
    return carts.length > 0 || configs.length > 0;
  } catch {
    return false;
  }
}

export class PicolspClientManager {
  public client?: PicolspLanguageClient;
  public compatibility?: CompatibilityResult;
  public resolution?: BinaryResolution;
  public readonly store = new SnapshotStore();
  private notificationDisposable?: vscode.Disposable;
  private stateDisposable?: vscode.Disposable;

  constructor(
    private readonly context: vscode.ExtensionContext,
    private readonly output: vscode.LogOutputChannel,
    private readonly onDidChange: () => void,
  ) {}

  get customEnabled(): boolean {
    return this.compatibility?.customEnabled === true;
  }

  get running(): boolean {
    return this.client?.state === State.Running;
  }

  private logInfo(message: string): void {
    this.output.info(message);
  }

  private logError(message: string, err?: unknown): void {
    const detail = err === undefined ? "" : `: ${err instanceof Error ? err.message : String(err)}`;
    this.output.error(`${message}${detail}`);
  }

  private notifyCompatibility(level: CompatibilityNotificationLevel, message: string): void {
    if (level === "error") {
      this.output.error(message);
      void vscode.window.showErrorMessage(message);
    } else {
      this.output.warn(message);
      void vscode.window.showWarningMessage(message);
    }
  }

  async start(): Promise<void> {
    await this.stop();
    this.store.clear();
    this.compatibility = undefined;
    this.resolution = undefined;
    const config = readWorkspaceConfig();
    let resolution: BinaryResolution;
    try {
      resolution = resolveBinary({
        binaryPath: config.binaryPath,
        extensionPath: this.context.extensionPath,
        platform: process.platform,
        arch: process.arch,
      });
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      this.logError("server binary resolution failed", err);
      void vscode.window.showErrorMessage(`PicoLSP: ${message}`);
      this.onDidChange();
      return;
    }
    this.resolution = resolution;
    this.logInfo(
      `Resolved PicoLSP server binary (${resolution.source}): ${resolution.path}`,
    );
    if (resolution.versionInfo) {
      this.logInfo(
        `Server binary version ${resolution.versionInfo.serverVersion} (target PICO-8 ${resolution.versionInfo.pico8Version}, budget protocols [${resolution.versionInfo.budgetProtocolVersions.join(",")}])`,
      );
    } else if (resolution.versionError) {
      this.output.warn(`PicoLSP: server version check failed: ${resolution.versionError}`);
    }

    const attachLua = config.attachToLua && (await workspaceHasPico8Markers());
    const selector: Array<vscode.DocumentFilter | string> = [
      { language: "pico8" },
      { language: "pico8-lua" },
    ];
    if (attachLua) {
      selector.push({ language: "lua", pattern: "**/*.lua" });
    }

    const serverOptions: ServerOptions = {
      command: resolution.path,
      transport: TransportKind.stdio,
    };
    const advertiseBudget = budgetProtocolEnabled(config);
    const clientOptions: LanguageClientOptions = {
      documentSelector: selector as never,
      outputChannel: this.output,
      traceOutputChannel: this.output,
      revealOutputChannelOn: RevealOutputChannelOn.Never,
      middleware: {
        workspace: {
          configuration: (params) =>
            params.items.map((item) => {
              const resource = item.scopeUri ? vscode.Uri.parse(item.scopeUri) : undefined;
              if (item.section === "picolsp" || item.section === undefined) {
                return readWorkspaceServerOverrides(resource);
              }
              return null;
            }),
        },
      },
    };

    const client = new PicolspLanguageClient(
      "picolsp",
      "PicoLSP",
      serverOptions,
      clientOptions,
      advertiseBudget,
    );
    this.client = client;
    this.notificationDisposable = client.onNotification(
      "picolsp/budget",
      (snapshot: BudgetSnapshot) => {
        if (!this.customEnabled) {
          return;
        }
        if (this.store.apply(snapshot)) {
          this.onDidChange();
        }
      },
    );
    this.stateDisposable = client.onDidChangeState((event) => {
      this.logInfo(`Language client state: ${event.oldState} -> ${event.newState}`);
      this.onDidChange();
    });

    this.logInfo(`Starting PicoLSP language server for extension ${EXTENSION_VERSION}`);
    try {
      await client.start();
    } catch (err) {
      this.logError("language client failed to start", err);
      void vscode.window.showErrorMessage(
        `PicoLSP: failed to start language server: ${err instanceof Error ? err.message : String(err)}`,
      );
      this.onDidChange();
      return;
    }

    const init = client.initializeResult as InitializeResult | undefined;
    this.compatibility = evaluateServerCompatibility(
      init,
      config,
      (level, message) => this.notifyCompatibility(level, message),
    );
    const serverVersion = init?.serverInfo?.version ?? "unknown";
    this.logInfo(
      `PicoLSP server initialized: version ${serverVersion}, custom budget=${this.compatibility.customEnabled} (${this.compatibility.reason})`,
    );
    await this.applyTrace(config);
    if (this.customEnabled) {
      await this.pullActiveEditor();
    } else {
      this.store.clear();
    }
    this.onDidChange();
  }

  async stop(): Promise<void> {
    this.notificationDisposable?.dispose();
    this.notificationDisposable = undefined;
    this.stateDisposable?.dispose();
    this.stateDisposable = undefined;
    const client = this.client;
    this.client = undefined;
    this.compatibility = undefined;
    this.store.clear();
    if (client) {
      try {
        await client.stop(2000);
      } catch (err) {
        this.logError("stopping language client failed", err);
      }
      try {
        await client.dispose();
      } catch {
        // Ignore disposal errors during shutdown.
      }
    }
    this.onDidChange();
  }

  async restart(): Promise<void> {
    this.logInfo("Restarting PicoLSP language server");
    await this.start();
  }

  async applyTrace(config: NormalizedExtensionConfig): Promise<void> {
    if (!this.client) {
      return;
    }
    const trace =
      config.trace === "verbose"
        ? Trace.Verbose
        : config.trace === "messages"
          ? Trace.Messages
          : Trace.Off;
    try {
      await this.client.setTrace(trace);
    } catch (err) {
      this.logError("setting trace level failed", err);
    }
  }

  async notifyConfigurationChanged(): Promise<void> {
    const config = readWorkspaceConfig();
    if (this.client && this.running) {
      try {
        await this.client.sendNotification("workspace/didChangeConfiguration", {
          settings: null,
        });
      } catch (err) {
        this.logError("sending configuration change failed", err);
      }
    }
    await this.applyTrace(config);
    if (this.customEnabled) {
      await this.pullActiveEditor();
    }
  }

  async pull(uri: string): Promise<void> {
    const client = this.client;
    if (!client || !this.running || !this.customEnabled) {
      return;
    }
    try {
      const result = await client.sendRequest<GetBudgetResponse>(
        "workspace/executeCommand",
        {
          command: "picolsp.getBudget",
          arguments: [{ uri }],
        },
      );
      if (
        result &&
        typeof result === "object" &&
        Array.isArray((result as GetBudgetResponse).snapshots)
      ) {
        if (this.store.applyMany((result as GetBudgetResponse).snapshots)) {
          this.onDidChange();
        }
      }
    } catch (err) {
      this.logError(`budget pull failed for ${uri}`, err);
      const message = err instanceof Error ? err.message : String(err);
      if (message.includes("disabled by configuration")) {
        this.store.clear();
        this.onDidChange();
      }
    }
  }

  async pullActiveEditor(): Promise<void> {
    const editor = vscode.window.activeTextEditor;
    if (!editor) {
      return;
    }
    const languageId = editor.document.languageId;
    if (languageId !== "pico8" && languageId !== "pico8-lua" && languageId !== "lua") {
      return;
    }
    await this.pull(editor.document.uri.toString());
  }

  versionInfoLines(): string[] {
    const init = this.client?.initializeResult as InitializeResult | undefined;
    const serverVersion =
      init?.serverInfo?.version ??
      this.resolution?.versionInfo?.serverVersion ??
      "unknown";
    const pico8Version =
      this.resolution?.versionInfo?.pico8Version ??
      TARGET_PICO8_VERSION;
    const advertised = this.compatibility?.budgetVersions ?? [];
    return [
      `PicoLSP extension version: ${EXTENSION_VERSION}`,
      `Minimum server version: ${MIN_SERVER_VERSION}`,
      `Pinned server version: ${PINNED_SERVER_VERSION}`,
      `Server binary: ${this.resolution?.path ?? "not found"} (${this.resolution?.source ?? "none"})`,
      `Server version: ${serverVersion}`,
      `Target PICO-8 version: ${pico8Version}`,
      `Budget protocol versions: extension [${SUPPORTED_BUDGET_PROTOCOL_VERSIONS.join(",")}], server [${advertised.join(",")}]`,
      `Custom budget protocol: ${this.customEnabled ? `enabled (v${this.compatibility?.protocolVersion})` : "disabled; standard LSP budget feedback remains available"}`,
    ];
  }
}
