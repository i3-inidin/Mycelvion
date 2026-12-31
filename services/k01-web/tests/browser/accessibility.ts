// Looks for what keeps people from using a page (WCAG 2.2, level AA), as far as a program can tell.

import assert from "node:assert/strict";

import axe from "axe-core";
import type { Page } from "playwright-core";

const RULES = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];
/** A usual window, and one with 320 pixels: as much as is left of it at 400 % (WCAG 1.4.10). */
const WIDTHS = [1280, 320];

/** Fails if something on the page breaks a rule, in light or dark, in a wide or a small window. */
export async function assertAccessible(page: Page): Promise<void> {
  await page.evaluate(axe.source);
  for (const colorScheme of ["light", "dark"] as const) {
    await page.emulateMedia({ colorScheme });
    for (const width of WIDTHS) {
      await page.setViewportSize({ width, height: 800 });
      const place = `${colorScheme}, ${String(width)} pixels`;
      const found = await page.evaluate(broken, RULES);
      assert.ok(found.length === 0, [place, ...found].join("\n"));
      const isCutOff = await page.evaluate(
        () => document.documentElement.scrollWidth > document.documentElement.clientWidth,
      );
      assert.equal(isCutOff, false, `${place}: a person has to scroll to the side`);
    }
  }
}

/** Runs inside of the page. Returns the rules that something breaks, and what it is. */
async function broken(rules: string[]): Promise<string[]> {
  const { violations } = await axe.run(document, { runOnly: { type: "tag", values: rules } });
  return violations.flatMap(({ id, nodes }) =>
    nodes.map(({ failureSummary = "", html }) => `${id}: ${html}: ${failureSummary}`),
  );
}
