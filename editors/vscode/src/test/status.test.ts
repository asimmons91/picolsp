import { describe, expect, it } from "vitest";

import { breakdownMarkdown } from "../breakdown";
import {
  BudgetMetric,
  BudgetSnapshot,
  compactStatusText,
  selectActiveContext,
  snapshotLevel,
  SnapshotStore,
} from "../status";

function metric(used: number, limit: number, level: BudgetMetric["level"] = "ok"): BudgetMetric {
  return {
    used,
    limit,
    remaining: Math.max(limit - used, 0),
    over: Math.max(used - limit, 0),
    level,
  };
}

function cart(
  uri: string,
  name: string,
  overrides: Partial<BudgetSnapshot> = {},
): BudgetSnapshot {
  return {
    protocolVersion: 1,
    state: "updated",
    unit: { uri, name, kind: "cart" },
    tokens: metric(100, 8192),
    characters: metric(500, 65535),
    warningThreshold: 90,
    contributors: [
      { label: "Tab 1", kind: "cart-tab", uri, tab: 0, tokens: 100, chars: 500, occurrences: 1 },
    ],
    ...overrides,
  };
}

describe("snapshot store and active context", () => {
  it("stores updates and removes snapshots", () => {
    const store = new SnapshotStore();
    const snap = cart("file:///tmp/game.p8", "game.p8");
    expect(store.apply(snap)).toBe(true);
    expect(store.get("file:///tmp/game.p8")?.unit.name).toBe("game.p8");
    expect(store.all()).toHaveLength(1);
    expect(store.apply({ protocolVersion: 1, state: "removed", unit: snap.unit })).toBe(true);
    expect(store.all()).toHaveLength(0);
    expect(store.applyMany([snap, cart("file:///tmp/b.p8", "b.p8")])).toBe(true);
    expect(store.all().map((s) => s.unit.uri)).toEqual([
      "file:///tmp/b.p8",
      "file:///tmp/game.p8",
    ]);
  });

  it("selects own cart/standalone snapshots, included lua parents, and unrelated none", () => {
    const cartUri = "file:///tmp/game.p8";
    const luaUri = "file:///tmp/lib.lua";
    const own = cart(cartUri, "game.p8");
    const parentA = cart("file:///tmp/a.p8", "a.p8", {
      contributors: [
        { label: "lib.lua", kind: "file", uri: luaUri, tokens: 10, chars: 50, occurrences: 2 },
      ],
    });
    const parentB = cart("file:///tmp/z.p8", "z.p8", {
      contributors: [
        { label: "lib.lua", kind: "file", uri: luaUri, tokens: 20, chars: 100 },
      ],
    });
    const standalone: BudgetSnapshot = {
      ...cart("file:///tmp/lone.lua", "lone.lua"),
      unit: { uri: "file:///tmp/lone.lua", name: "lone.lua", kind: "standalone" },
      contributors: [
        { label: "lone.lua", kind: "file", uri: "file:///tmp/lone.lua", tokens: 1, chars: 2 },
      ],
    };
    const snapshots = [parentB, own, parentA, standalone];
    const cartContext = selectActiveContext(snapshots, cartUri);
    expect(cartContext?.snapshots).toHaveLength(1);
    expect(cartContext?.primary.unit.name).toBe("game.p8");
    expect(cartContext?.parents).toBe(0);
    const luaContext = selectActiveContext(snapshots, luaUri);
    expect(luaContext?.snapshots.map((s) => s.unit.uri)).toEqual([
      "file:///tmp/a.p8",
      "file:///tmp/z.p8",
    ]);
    expect(luaContext?.primary.unit.uri).toBe("file:///tmp/a.p8");
    expect(luaContext?.parents).toBe(1);
    const loneContext = selectActiveContext(snapshots, "file:///tmp/lone.lua");
    expect(loneContext?.primary.unit.kind).toBe("standalone");
    expect(selectActiveContext(snapshots, "file:///tmp/unrelated.lua")).toBeUndefined();
    expect(selectActiveContext(snapshots, undefined)).toBeUndefined();
  });

  it("formats compact status text, flags, standalone prefix, and parent suffix", () => {
    const snap = cart("file:///tmp/game.p8", "game.p8");
    expect(compactStatusText(snap)).toBe("PICO-8 100/8192 tok · 500/65535 ch");
    expect(compactStatusText(snap, 2)).toBe("PICO-8 100/8192 tok · 500/65535 ch (+2)");
    const warning = {
      ...snap,
      tokens: metric(7373, 8192, "warning"),
    };
    expect(compactStatusText(warning)).toBe("PICO-8 7373/8192 tok · 500/65535 ch !");
    expect(compactStatusText(warning, 1)).toBe(
      "PICO-8 7373/8192 tok · 500/65535 ch ! (+1)",
    );
    const limit = {
      ...snap,
      characters: metric(65536, 65535, "limit"),
    };
    expect(compactStatusText(limit)).toBe("PICO-8 100/8192 tok · 65536/65535 ch !!");
    const standalone: BudgetSnapshot = {
      ...snap,
      unit: { uri: "file:///tmp/lone.lua", name: "lone.lua", kind: "standalone" },
      tokens: metric(10, 8192, "warning"),
    };
    expect(compactStatusText(standalone)).toBe(
      "PICO-8 (standalone) 10/8192 tok · 500/65535 ch !",
    );
    expect(snapshotLevel(snap)).toBe("ok");
    expect(snapshotLevel(warning)).toBe("warning");
    expect(snapshotLevel(limit)).toBe("limit");
  });
});

describe("breakdown markdown", () => {
  it("renders canonical cart breakdown and totals", () => {
    const cartUri = "file:///tmp/game.p8";
    const libUri = "file:///tmp/lib.lua";
    const snap = cart(cartUri, "game.p8", {
      tokens: metric(7420, 8192),
      characters: metric(41200, 65535),
      contributors: [
        {
          label: "Tab 1 (init)",
          kind: "cart-tab",
          uri: cartUri,
          tab: 0,
          tokens: 3000,
          chars: 18000,
          occurrences: 1,
        },
        {
          label: "lib.lua",
          kind: "file",
          uri: libUri,
          tokens: 4420,
          chars: 23200,
          occurrences: 2,
        },
      ],
    });
    const markdown = breakdownMarkdown([snap]);
    for (const expected of [
      "# PICO-8 Budget — game.p8",
      "**Tokens:** 7420 / 8192 (772 remaining)",
      "**Characters:** 41200 / 65535 (24335 remaining)",
      "**Warning threshold:** 90%",
      "| Contributor | Kind | Tokens | Characters |",
      "| Tab 1 (init) | cart-tab | 3000 | 18000 |",
      "| lib.lua | file | 4420 | 23200 |",
      "| **Total** | | **7420** | **41200** |",
    ]) {
      expect(markdown).toContain(expected);
    }
    expect(markdown).not.toContain("This file contributes");
    const included = breakdownMarkdown([snap], libUri);
    expect(included).toContain(
      "This file contributes: 4420 tokens, 23200 characters (occurrences: 2)",
    );
  });

  it("handles over-limit suffix, standalone title, missing occurrences, and escaping", () => {
    const over = cart("file:///tmp/over.p8", "over.p8", {
      tokens: metric(8290, 8192, "limit"),
      characters: metric(10, 65535),
      contributors: [
        { label: "a|b", kind: "file", uri: "file:///tmp/a.lua", tokens: 1, chars: 2 },
      ],
    });
    const markdown = breakdownMarkdown([over], "file:///tmp/a.lua");
    expect(markdown).toContain("**Tokens:** 8290 / 8192 (98 over)");
    expect(markdown).toContain("(occurrences: 1)");
    expect(markdown).toContain("| a\\|b | file | 1 | 2 |");
    const standalone = cart("file:///tmp/lone.lua", "lone.lua", {
      unit: { uri: "file:///tmp/lone.lua", name: "lone.lua", kind: "standalone" },
    });
    const smd = breakdownMarkdown([standalone]);
    expect(smd).toContain("PICO-8 (standalone)");
    expect(smd).toContain("lone.lua");
    const both = breakdownMarkdown([over, standalone]);
    expect(both).toContain("\n\n---\n\n");
  });
});
