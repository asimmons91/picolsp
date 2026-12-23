export interface BudgetUnit {
  uri: string;
  name: string;
  kind: "cart" | "standalone";
}

export interface BudgetMetric {
  used: number;
  limit: number;
  remaining: number;
  over: number;
  level: "ok" | "warning" | "limit";
}

export interface BudgetContributor {
  label: string;
  kind: "cart-tab" | "file" | string;
  uri: string;
  tab?: number;
  tokens: number;
  chars: number;
  occurrences?: number;
}

export interface BudgetSnapshot {
  protocolVersion: number;
  state: "updated" | "removed";
  unit: BudgetUnit;
  tokens?: BudgetMetric;
  characters?: BudgetMetric;
  warningThreshold?: number;
  contributors?: BudgetContributor[];
}

export interface GetBudgetResponse {
  protocolVersion: number;
  snapshots: BudgetSnapshot[];
}

export class SnapshotStore {
  private readonly map = new Map<string, BudgetSnapshot>();

  apply(snapshot: BudgetSnapshot): boolean {
    if (!snapshot || !snapshot.unit || typeof snapshot.unit.uri !== "string") {
      return false;
    }
    const uri = snapshot.unit.uri;
    if (snapshot.state === "removed") {
      return this.map.delete(uri);
    }
    if (snapshot.state !== "updated") {
      return false;
    }
    this.map.set(uri, JSON.parse(JSON.stringify(snapshot)) as BudgetSnapshot);
    return true;
  }

  applyMany(snapshots: readonly BudgetSnapshot[] | undefined): boolean {
    let changed = false;
    for (const snapshot of snapshots ?? []) {
      if (this.apply(snapshot)) {
        changed = true;
      }
    }
    return changed;
  }

  get(uri: string): BudgetSnapshot | undefined {
    return this.map.get(uri);
  }

  all(): BudgetSnapshot[] {
    return Array.from(this.map.values()).sort((a, b) => a.unit.uri.localeCompare(b.unit.uri));
  }

  clear(): void {
    this.map.clear();
  }
}

export interface ActiveBudgetContext {
  snapshots: BudgetSnapshot[];
  primary: BudgetSnapshot;
  activeUri: string;
  parents: number;
}

/**
 * Active-context selection (§6.1): own cart/standalone snapshot, otherwise
 * parent snapshots for an included `.lua` sorted by unit URI ascending.
 */
export function selectActiveContext(
  snapshots: Iterable<BudgetSnapshot>,
  activeUri: string | undefined,
): ActiveBudgetContext | undefined {
  if (!activeUri) {
    return undefined;
  }
  const list: BudgetSnapshot[] = [];
  for (const snapshot of snapshots) {
    if (snapshot.state === "updated" && snapshot.unit) {
      list.push(snapshot);
    }
  }
  const own = list.find((snapshot) => snapshot.unit.uri === activeUri);
  if (own && (own.unit.kind === "cart" || own.unit.kind === "standalone")) {
    return { snapshots: [own], primary: own, activeUri, parents: 0 };
  }
  const parents = list
    .filter(
      (snapshot) =>
        snapshot.unit.uri !== activeUri &&
        (snapshot.contributors ?? []).some(
          (contributor) => contributor.uri === activeUri && contributor.kind === "file",
        ),
    )
    .sort((a, b) => (a.unit.uri < b.unit.uri ? -1 : a.unit.uri > b.unit.uri ? 1 : 0));
  if (parents.length === 0) {
    return undefined;
  }
  return {
    snapshots: parents,
    primary: parents[0],
    activeUri,
    parents: parents.length - 1,
  };
}

export type BudgetLevel = "ok" | "warning" | "limit";

export function snapshotLevel(snapshot: BudgetSnapshot): BudgetLevel {
  const levels = [snapshot.tokens?.level, snapshot.characters?.level];
  if (levels.includes("limit")) {
    return "limit";
  }
  if (levels.includes("warning")) {
    return "warning";
  }
  return "ok";
}

/** Shared compact status text (§6.2). */
export function compactStatusText(snapshot: BudgetSnapshot, parentCount = 0): string {
  const prefix = snapshot.unit.kind === "standalone" ? "PICO-8 (standalone)" : "PICO-8";
  const tokens = snapshot.tokens;
  const characters = snapshot.characters;
  const level = snapshotLevel(snapshot);
  const flags = level === "limit" ? " !!" : level === "warning" ? " !" : "";
  const parents = parentCount > 0 ? ` (+${parentCount})` : "";
  return `${prefix} ${tokens?.used ?? 0}/${tokens?.limit ?? 0} tok · ${characters?.used ?? 0}/${characters?.limit ?? 0} ch${flags}${parents}`;
}
