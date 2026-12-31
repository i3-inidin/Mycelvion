// Tests what a person has to enter to halt something, and what K01 gets of it.

import assert from "node:assert/strict";
import { test } from "node:test";

import { sentOf } from "../src/adapters/k01/halts.ts";
import type { Scope } from "../src/domain/halts/halt.ts";
import { type Draft, type DraftFaults, orderFrom } from "../src/domain/halts/order.ts";

const ID = "019b7000-0000-7000-8000-000000000001";
const DRAFT: Draft = {
  scope: "tool",
  target: " erp-payments ",
  effect: "stop",
  reason: "misuse",
  text: " It pays twice. ",
  review: "",
};

test("K01 gets what the person has entered, and nothing that they have left out", () => {
  assert.deepEqual(sent(DRAFT), {
    scope: "tool",
    target: "erp-payments",
    effect: "stop",
    reason: { code: "misuse", text: "It pays twice." },
  });
  const all: Draft = { ...DRAFT, scope: "installation", text: " ", review: "R/2026-7" };
  assert.deepEqual(sent(all), {
    scope: "installation",
    effect: "stop",
    reason: { code: "misuse" },
    review_ref: "R/2026-7",
  });
  // Only a halt of the installation can have a review.
  assert.deepEqual(sent({ ...all, scope: "area", effect: "read_only" }), {
    scope: "area",
    target: "estonia",
    effect: "read_only",
    reason: { code: "misuse" },
  });
});

test("a name that would stop nothing is no order", () => {
  const cases: readonly [Scope, string, boolean][] = [
    ["agent", `a-${"1".repeat(26)}`, true],
    ["agent", ID, false],
    ["tool", "erp-payments@2", false],
    ["tool", ID, false],
    ["tool", ID.replace("-7", "-4"), false],
    ["tool", "ERP", false],
    ["tool", "", false],
    ["tool", "x".repeat(64), false],
    ["action_type", "mail.send", true],
    ["action_type", "mail", false],
    ["task", ID, true],
    ["task", "019b7000", false],
    ["token", ID, true],
    ["key", "k14.release/main@3", true],
    ["key", "k14.release/main", false],
    ["key", `k14.release/${"x".repeat(240)}@3`, false],
  ];
  for (const [scope, target, isName] of cases) {
    const expected = isName ? undefined : { target: "wrong_form" };
    assert.deepEqual(faultsOf({ ...DRAFT, scope, target }), expected, `${scope} ${target}`);
  }
});

test("a person learns everything at once that is wrong", () => {
  const nothing: Draft = { ...DRAFT, scope: undefined, reason: undefined };
  assert.deepEqual(faultsOf({ ...nothing, text: "x".repeat(501) }), {
    scope: "missing",
    reason: "missing",
    text: "too_long",
  });
  const all: Draft = { ...DRAFT, scope: "installation" };
  assert.deepEqual(faultsOf({ ...all, review: "my review" }), { review: "wrong_form" });
  assert.deepEqual(faultsOf({ ...all, review: "x".repeat(257) }), { review: "wrong_form" });
});

function sent(draft: Draft): object {
  const result = orderFrom(draft, "estonia");
  assert.ok("order" in result);
  return sentOf(result.order);
}

function faultsOf(draft: Draft): DraftFaults | undefined {
  const result = orderFrom(draft, "estonia");
  return "faults" in result ? result.faults : undefined;
}
