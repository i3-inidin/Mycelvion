// Shows that linter and compiler refuse what guideline 5.3 forbids. A check that finds nothing
// looks the same as one that does not run, so every rule meets a file that breaks it.

import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { basename, join } from "node:path";
import process from "node:process";
import { after, before, test } from "node:test";

const TOOLS = join(import.meta.dirname, "..");

/** Files that break one rule each: one of the linter, or one of the compiler by its number. */
const FAULTS: readonly (readonly [rule: string, source: string])[] = [
  ["@typescript-eslint/no-explicit-any", "const anything: any = 1;"],
  ["@typescript-eslint/no-floating-promises", "Promise.resolve();"],
  [
    "@typescript-eslint/switch-exhaustiveness-check",
    [
      'function open(state: "on" | "off" | "unknown"): boolean {',
      '  switch (state) { case "on": return true; case "off": return false; }',
      "}",
    ].join("\n"),
  ],
  ["complexity", wrapped(repeated(15, "if (total > 1) total += 1;"))],
  ["max-depth", wrapped(`${"if (total > 1) { ".repeat(5)}total += 1;${" }".repeat(5)}`)],
  ["max-lines", repeated(500, "// One line more.")],
  ["max-lines-per-function", wrapped(repeated(80, "total += 1;"))],
  ["max-params", "function join(a: 1, b: 1, c: 1, d: 1, e: 1, f: 1): void {}"],
  ["mycelvion/documented", "export const undocumented = 1;"],
  ["mycelvion/documented", "/** One. */\nexport class One { get(): number { return 1; } }"],
  ["mycelvion/line-length", `// ${"x".repeat(118)}`],
  ["no-empty", 'try { JSON.parse("{"); } catch {}'],
  ["TS1294", "enum Colour { Red }"],
  ["TS2322", "const list: number[] = []; const first: number = list[0];"],
  ["TS2375", "const settings: { name?: string } = { name: undefined };"],
  ["TS7006", "function echo(value) { return value; }"],
];

const CORRECT = `// A file without a fault.

/** Adds the numbers of a list. */
export function sum(values: readonly number[]): number {
  return values.reduce((total, value) => total + value, 0);
}

/** Counts something. */
export class Counter {
  #count = 0;

  /** Counts one more and returns the number so far. */
  next(): number {
    this.#count += 1;
    return this.#count;
  }
}
`;

const place = mkdtempSync(join(tmpdir(), "refusals-"));
const found = new Map<string, Set<string>>();

before(() => {
  const settings = { extends: join(TOOLS, "tsconfig.base.json"), include: ["."] };
  writeFileSync(join(place, "tsconfig.json"), JSON.stringify(settings));
  writeFileSync(join(place, "package.json"), JSON.stringify({ type: "module" }));
  writeFileSync(join(place, "correct.ts"), CORRECT);
  writeFileSync(join(place, "header.ts"), "const first = 1;\n");
  for (const [index, [, source]] of FAULTS.entries()) {
    writeFileSync(join(place, fileOf(index)), `// Breaks one rule.\n\n${source}\n`);
  }
  lint();
  compile();
});

after(() => {
  rmSync(place, { recursive: true });
});

for (const [index, [rule]] of FAULTS.entries()) {
  test(`refuses file ${String(index)}, which breaks ${rule}`, () => {
    assert.ok(found.get(fileOf(index))?.has(rule), `found ${described(fileOf(index))}`);
  });
}

test("refuses a file without a header", () => {
  assert.ok(found.get("header.ts")?.has("mycelvion/header"), `found ${described("header.ts")}`);
});

test("accepts a file without a fault", () => {
  assert.equal(described("correct.ts"), "nothing");
});

/** Returns the name of the file with a fault. */
function fileOf(index: number): string {
  return `fault-${String(index)}.ts`;
}

/** Returns a line several times. */
function repeated(times: number, line: string): string {
  return `${line}\n`.repeat(times);
}

/** Returns a function with the given lines. */
function wrapped(lines: string): string {
  return `function count(): number {\n  let total = 0;\n${lines}\n  return total;\n}`;
}

/** Names what was found in a file. */
function described(file: string): string {
  return [...(found.get(file) ?? [])].join(", ") || "nothing";
}

/** Notes something that was found in a file. */
function note(file: string, name: string): void {
  found.set(file, (found.get(file) ?? new Set()).add(name));
}

/** Runs one of the tools in the directory with the files and returns its output. */
function run(program: string, ...options: string[]): string {
  const command = [join(TOOLS, "node_modules", program), ...options];
  const result = spawnSync(process.execPath, command, { cwd: place, encoding: "utf8" });
  assert.equal(result.stderr, "");
  return result.stdout;
}

/** Notes what the linter finds. */
function lint(): void {
  const config = join(TOOLS, "eslint.config.js");
  const output = run("eslint/bin/eslint.js", "--config", config, "--format", "json", ".");
  const files = JSON.parse(output) as { filePath: string; messages: { ruleId: string | null }[] }[];
  for (const { filePath, messages } of files) {
    for (const { ruleId } of messages) {
      note(basename(filePath), ruleId ?? "cannot be read");
    }
  }
}

/** Notes what the compiler finds. */
function compile(): void {
  const output = run("typescript/bin/tsc", "--project", place, "--pretty", "false");
  for (const [, file, code] of output.matchAll(/^(\S+)\(\d+,\d+\): error (TS\d+):/gm)) {
    if (file !== undefined && code !== undefined) {
      note(file, code);
    }
  }
}
