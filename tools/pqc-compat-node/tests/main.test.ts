// Tests of the command line; what the tasks do is tested together with the Rust side.

import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { join } from "node:path";
import process from "node:process";
import { test } from "node:test";

const PROGRAM = join(import.meta.dirname, "../src/main.ts");

/** Starts the program with some words and waits for its end. */
function run(words: string[]): { status: number | null; stderr: string } {
  return spawnSync(process.execPath, [PROGRAM, ...words], { encoding: "utf8" });
}

test("unclear tasks are refused", () => {
  const directory = import.meta.dirname;
  for (const words of [
    [],
    ["serve"],
    ["serve", directory, "127.0.0.1:1"],
    ["dial", directory],
    ["dial", directory, "127.0.0.1:1", "more"],
    ["unknown", directory],
  ]) {
    const { status, stderr } = run(words);
    assert.notEqual(status, 0, words.join(" "));
    assert.match(stderr, /usage: /, words.join(" "));
  }
});

test("a directory without certificates is an error", () => {
  const { status, stderr } = run(["serve", import.meta.dirname]);
  assert.notEqual(status, 0);
  assert.match(stderr, /authority\.pem/);
});
