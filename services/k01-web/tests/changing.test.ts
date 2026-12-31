// Tests values that change over time.

import assert from "node:assert/strict";
import { test } from "node:test";

import { Changing } from "../src/domain/changing.ts";

test("whoever follows a value learns of every change until they leave", () => {
  const value = new Changing(1);
  const seen: number[] = [];
  const leave = value.follow(() => {
    seen.push(value.now());
  });
  value.set(2);
  value.set(3);
  leave();
  value.set(4);
  assert.deepEqual(seen, [2, 3]);
  assert.equal(value.now(), 4);
});

test("a follower may leave while the others are told", () => {
  const value = new Changing("a");
  const told: string[] = [];
  const leave = value.follow(() => {
    told.push("first");
    leave();
  });
  value.follow(() => {
    told.push("second");
  });
  value.set("b");
  value.set("c");
  assert.deepEqual(told, ["first", "second", "second"]);
});
