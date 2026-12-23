import { BudgetContributor, BudgetMetric, BudgetSnapshot } from "./status";

function escapeCell(value: unknown): string {
  return String(value ?? "")
    .replace(/\r/g, " ")
    .replace(/\n/g, " ")
    .replace(/\|/g, "\\|");
}

function metricSuffix(metric: BudgetMetric | undefined): string {
  const used = metric?.used ?? 0;
  const limit = metric?.limit ?? 0;
  const over = metric?.over ?? Math.max(used - limit, 0);
  if (over > 0) {
    return `${over} over`;
  }
  const remaining = metric?.remaining ?? Math.max(limit - used, 0);
  return `${remaining} remaining`;
}

function contributorOccurrences(contributor: BudgetContributor): number {
  const value = contributor.occurrences;
  return typeof value === "number" && value >= 1 ? value : 1;
}

/** Shared canonical Markdown breakdown document (§6.3). */
export function breakdownMarkdown(
  snapshots: readonly BudgetSnapshot[],
  activeUri?: string,
): string {
  const sections: string[] = [];
  for (const snapshot of snapshots) {
    const unit = snapshot.unit;
    const tokens = snapshot.tokens;
    const characters = snapshot.characters;
    const title =
      unit.kind === "standalone"
        ? `# PICO-8 Budget — PICO-8 (standalone) — ${unit.name}`
        : `# PICO-8 Budget — ${unit.name}`;
    const lines: string[] = [title, ""];
    lines.push(
      `**Tokens:** ${tokens?.used ?? 0} / ${tokens?.limit ?? 0} (${metricSuffix(tokens)})`,
    );
    lines.push(
      `**Characters:** ${characters?.used ?? 0} / ${characters?.limit ?? 0} (${metricSuffix(characters)})`,
    );
    lines.push(`**Warning threshold:** ${snapshot.warningThreshold ?? 90}%`);
    if (activeUri && activeUri !== unit.uri) {
      let totalTokens = 0;
      let totalChars = 0;
      let totalOccurrences = 0;
      let found = false;
      for (const contributor of snapshot.contributors ?? []) {
        if (contributor.uri === activeUri) {
          found = true;
          totalTokens += contributor.tokens ?? 0;
          totalChars += contributor.chars ?? 0;
          totalOccurrences += contributorOccurrences(contributor);
        }
      }
      if (found) {
        lines.push(
          `This file contributes: ${totalTokens} tokens, ${totalChars} characters (occurrences: ${totalOccurrences})`,
        );
      }
    }
    lines.push("");
    lines.push("| Contributor | Kind | Tokens | Characters |");
    lines.push("|---|---|---:|---:|");
    for (const contributor of snapshot.contributors ?? []) {
      lines.push(
        `| ${escapeCell(contributor.label)} | ${escapeCell(contributor.kind)} | ${contributor.tokens ?? 0} | ${contributor.chars ?? 0} |`,
      );
    }
    lines.push(
      `| **Total** | | **${tokens?.used ?? 0}** | **${characters?.used ?? 0}** |`,
    );
    sections.push(lines.join("\n"));
  }
  return sections.join("\n\n---\n\n");
}
