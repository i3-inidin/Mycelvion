// Tests what a person learns when a call to K01 has no result.

import assert from "node:assert/strict";
import { test } from "node:test";

import { Failure, type FailureKind } from "@mycelvion/contract";
import { Catalogue } from "@mycelvion/problem";

import { answered, troubleOf } from "../src/adapters/k01/failures.ts";
import errors from "../src/adapters/k01/generated/k01.errors.v1.json" with { type: "json" };
import { Trouble, type TroubleText } from "../src/domain/trouble.ts";

const K01 = Catalogue.load("k01", errors);
const K02 = Catalogue.shared("k02");

test("every failure has its text and the reference for support", () => {
  const cases: readonly [FailureKind, unknown, TroubleText][] = [
    ["refused", K01.create("forbidden.signed_out"), "sign_in"],
    ["refused", K01.create("unavailable.too_many"), "try_again_later"],
    ["refused", K01.create("internal.unexpected"), "being_looked_at"],
    ["refused", K01.create("forbidden.foreign_page"), "other_session"],
    ["refused", K01.create("halted.halt"), "paused"],
    ["refused", K01.create("halted.halt_state"), "halts_unknown"],
    ["refused", K01.create("halted.undecided"), "undecided"],
    ["refused", K01.create("conflict.halt_state"), "halt_changed"],
    ["refused", K01.create("conflict.same_person"), "another_person"],
    ["refused", K01.create("conflict.halt_limit"), "too_many_halts"],
    ["bad_answer", new Error("another type"), "reload"],
    ["unreachable", new Error("no way"), "no_connection"],
  ];
  for (const [kind, cause, text] of cases) {
    const failure = new Failure(kind, "getSession", "run-1", cause);
    const trouble = troubleOf(failure);
    assert.equal(trouble.text, text);
    assert.equal(trouble.reference, "run-1");
    assert.equal(trouble.cause, failure);
  }
});

test("a code that this page does not know is of a newer platform", () => {
  const unknown = K02.create("forbidden.denied");
  const failure = new Failure("refused", "getSession", undefined, unknown);
  assert.equal(troubleOf(failure).text, "reload");
});

test("only failures become troubles", async () => {
  assert.equal(await answered(Promise.resolve(1)), 1);
  const failure = new Failure("unreachable", "getSession", undefined, new Error("no way"));
  await assert.rejects(answered(Promise.reject(failure)), Trouble);
  const fault = new TypeError("no such thing");
  await assert.rejects(answered(Promise.reject(fault)), fault);
});
