import * as vscode from "vscode";

import { breakdownMarkdown } from "./breakdown";
import { PicolspClientManager, readWorkspaceConfig } from "./client";
import { EXTENSION_VERSION, NormalizedExtensionConfig } from "./settings";
import {
  BudgetSnapshot,
  compactStatusText,
  selectActiveContext,
  snapshotLevel,
} from "./status";

const DOCUMENTATION_URL = "https://github.com/asimmons91/picolsp/blob/main/README.md";

let manager: PicolspClientManager | undefined;

function configsNeedRestart(previous: NormalizedExtensionConfig, next: NormalizedExtensionConfig): boolean {
  return (
    previous.binaryPath !== next.binaryPath ||
    previous.attachToLua !== next.attachToLua ||
    previous.server.experimental.budgetNotifications !==
      next.server.experimental.budgetNotifications
  );
}

export async function activate(context: vscode.ExtensionContext): Promise<Record<string, unknown>> {
  const output = vscode.window.createOutputChannel("PicoLSP", { log: true });
  context.subscriptions.push(output);
  output.info(`Activating PicoLSP extension ${EXTENSION_VERSION} (target PICO-8 0.2.7)`);

  const statusBarItem = vscode.window.createStatusBarItem(
    vscode.StatusBarAlignment.Right,
    100,
  );
  statusBarItem.name = "PicoLSP Budget";
  statusBarItem.command = "picolsp.showBudgetBreakdown";
  context.subscriptions.push(statusBarItem);

  let activeStatusText: string | undefined;

  const currentConfig = (resource?: vscode.Uri): NormalizedExtensionConfig =>
    readWorkspaceConfig(resource);

  const updateStatusBar = (): void => {
    const editor = vscode.window.activeTextEditor;
    if (!editor || !manager || !manager.customEnabled) {
      statusBarItem.hide();
      activeStatusText = undefined;
      return;
    }
    const uri = editor.document.uri.toString();
    const contextSelection = selectActiveContext(manager.store.all(), uri);
    if (!contextSelection) {
      statusBarItem.hide();
      activeStatusText = undefined;
      return;
    }
    activeStatusText = compactStatusText(
      contextSelection.primary,
      contextSelection.parents,
    );
    statusBarItem.text = activeStatusText;
    statusBarItem.command = "picolsp.showBudgetBreakdown";
    const markdown = breakdownMarkdown(contextSelection.snapshots, uri);
    statusBarItem.tooltip = new vscode.MarkdownString(markdown);
    const level = snapshotLevel(contextSelection.primary);
    if (level === "limit") {
      statusBarItem.backgroundColor = new vscode.ThemeColor(
        "statusBarItem.errorBackground",
      );
    } else if (level === "warning") {
      statusBarItem.backgroundColor = new vscode.ThemeColor(
        "statusBarItem.warningBackground",
      );
    } else {
      statusBarItem.backgroundColor = undefined;
    }
    statusBarItem.show();
  };

  const clientManager = new PicolspClientManager(context, output, updateStatusBar);
  manager = clientManager;

  const register = (command: string, handler: (...args: unknown[]) => unknown): void => {
    context.subscriptions.push(
      vscode.commands.registerCommand(command, async (...args: unknown[]) => {
        try {
          return await handler(...args);
        } catch (err) {
          const message = err instanceof Error ? err.message : String(err);
          output.error(`Command ${command} failed: ${message}`);
          void vscode.window.showErrorMessage(`PicoLSP: ${message}`);
          return undefined;
        }
      }),
    );
  };

  register("picolsp.restartServer", async () => {
    output.info("Restarting PicoLSP language server (command)");
    await clientManager.restart();
  });

  register("picolsp.showLogs", () => {
    output.show(true);
  });

  register("picolsp.showBudgetBreakdown", async () => {
    const editor = vscode.window.activeTextEditor;
    if (!editor) {
      void vscode.window.showInformationMessage("PicoLSP: no active editor.");
      return;
    }
    if (!clientManager.running || !clientManager.customEnabled) {
      void vscode.window.showInformationMessage(
        "PicoLSP: the custom budget protocol is not active for the language server.",
      );
      return;
    }
    const uri = editor.document.uri.toString();
    const selection = selectActiveContext(clientManager.store.all(), uri);
    if (!selection) {
      void vscode.window.showInformationMessage(
        "PicoLSP: no PICO-8 budget context for this file.",
      );
      return;
    }
    const markdown = breakdownMarkdown(selection.snapshots, uri);
    const doc = await vscode.workspace.openTextDocument({
      language: "markdown",
      content: markdown,
    });
    await vscode.window.showTextDocument(doc, { preview: false });
  });

  register("picolsp.showVersionInfo", () => {
    const lines = clientManager.versionInfoLines();
    lines.forEach((line) => output.info(line));
    void vscode.window.showInformationMessage(lines.join("\n"));
    return lines;
  });

  register("picolsp.openDocumentation", async () => {
    await vscode.env.openExternal(vscode.Uri.parse(DOCUMENTATION_URL));
  });

  register("picolsp.enableForCurrentFile", async () => {
    const editor = vscode.window.activeTextEditor;
    if (!editor) {
      void vscode.window.showInformationMessage("PicoLSP: no active editor.");
      return;
    }
    const languageId = editor.document.languageId;
    if (languageId !== "lua") {
      if (languageId === "pico8-lua") {
        void vscode.window.showInformationMessage(
          "PicoLSP: this file is already in PICO-8 Lua mode.",
        );
        return;
      }
      void vscode.window.showWarningMessage(
        "PicoLSP: 'Enable for this Lua File' is only available for Lua files.",
      );
      return;
    }
    await vscode.languages.setTextDocumentLanguage(editor.document, "pico8-lua");
    output.info(`Enabled pico8-lua language mode for ${editor.document.uri.toString()}`);
    await clientManager.pull(editor.document.uri.toString());
  });

  context.subscriptions.push(
    vscode.window.onDidChangeActiveTextEditor(() => {
      updateStatusBar();
      void clientManager.pullActiveEditor();
    }),
    vscode.workspace.onDidChangeWorkspaceFolders(async () => {
      await clientManager.restart();
    }),
  );

  let lastConfig = currentConfig();
  let configQueue: Promise<void> = Promise.resolve();
  const affectsPicolsp = (event: vscode.ConfigurationChangeEvent): boolean => {
    if (event.affectsConfiguration("picolsp")) {
      return true;
    }
    return (vscode.workspace.workspaceFolders ?? []).some((folder) =>
      event.affectsConfiguration("picolsp", folder.uri),
    );
  };
  context.subscriptions.push(
    vscode.workspace.onDidChangeConfiguration((event) => {
      if (!affectsPicolsp(event)) {
        return;
      }
      configQueue = configQueue
        .then(async () => {
          const nextConfig = currentConfig();
          if (configsNeedRestart(lastConfig, nextConfig)) {
            lastConfig = nextConfig;
            output.info("PicoLSP configuration change requires server restart");
            await clientManager.restart();
          } else {
            lastConfig = nextConfig;
            await clientManager.notifyConfigurationChanged();
          }
          updateStatusBar();
        })
        .catch((err) => {
          const message = err instanceof Error ? err.message : String(err);
          output.error(`PicoLSP configuration update failed: ${message}`);
        });
    }),
  );

  await clientManager.start();
  updateStatusBar();
  if (vscode.window.activeTextEditor) {
    void clientManager.pullActiveEditor();
  }

  const snapshots = (): BudgetSnapshot[] => clientManager.store.all();

  return {
    get client() {
      return clientManager.client;
    },
    get compatibility() {
      return clientManager.compatibility;
    },
    get resolution() {
      return clientManager.resolution;
    },
    get snapshots() {
      return snapshots();
    },
    get activeStatusText() {
      return activeStatusText;
    },
    get statusBarItem() {
      return statusBarItem;
    },
    get outputChannel() {
      return output;
    },
    manager: clientManager,
    updateStatusBar,
  };
}

export async function deactivate(): Promise<void> {
  if (manager) {
    const current = manager;
    manager = undefined;
    await current.stop();
  }
}
