// Tests what the watch over a session makes of the news of other tabs, by a clock of the test.

import assert from "node:assert/strict";
import { test } from "node:test";
import { setImmediate } from "node:timers/promises";

import { begin, MINUTE, pass, SECOND, troubleOf } from "./stand-in/sessions.ts";

test("while another tab goes on with a session, nothing ends it here", async (t) => {
  const { heard, k01, watch } = begin(t, 5 * MINUTE);
  await pass(t, 5 * MINUTE - 2 * SECOND);
  watch.hear("going_on");
  await pass(t, 12 * SECOND);
  // K01 has said several times that it knows of no session.
  assert.deepEqual([watch.state.now(), heard], [{ kind: "checking" }, []]);
  k01.unusedUntil = 35 * MINUTE;
  watch.hear("changed");
  await setImmediate();
  assert.deepEqual([watch.state.now(), heard], [{ kind: "quiet" }, []]);
});

test("when another tab could not go on with a session, it is over here at once", async (t) => {
  const { heard, watch } = begin(t, 5 * MINUTE);
  await pass(t, 5 * MINUTE - 2 * SECOND);
  watch.hear("going_on");
  await pass(t, 12 * SECOND);
  watch.hear("changed");
  await setImmediate();
  assert.deepEqual(heard, ["over"]);
});

test("another tab that says nothing any more keeps the end back for 30 seconds", async (t) => {
  const { heard, watch } = begin(t, 5 * MINUTE);
  await pass(t, 5 * MINUTE - 2 * SECOND);
  watch.hear("going_on");
  await pass(t, 29 * SECOND);
  assert.deepEqual([watch.state.now().kind, heard], ["checking", []]);
  await pass(t, 2 * SECOND);
  assert.deepEqual(heard, ["over"]);
});

test("what has kept a person from going on is gone when another tab has gone on", async (t) => {
  const { k01, watch } = begin(t, 5 * MINUTE);
  await pass(t, 3 * MINUTE + SECOND);
  k01.failing = { text: "try_again_later" };
  await watch.goOn();
  k01.failing = undefined;
  watch.wake();
  await setImmediate();
  const state = watch.state.now();
  // A look alone changes nothing about it.
  assert.ok(state.kind === "ending");
  assert.deepEqual(state.trouble, troubleOf("try_again_later"));
  k01.unusedUntil += 10 * MINUTE;
  watch.hear("changed");
  await setImmediate();
  await pass(t, 10 * MINUTE + SECOND);
  const later = watch.state.now();
  assert.ok(later.kind === "ending");
  assert.equal(later.trouble, undefined);
});
