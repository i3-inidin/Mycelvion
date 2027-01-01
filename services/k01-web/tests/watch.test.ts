// Tests how a session is watched while the person does nothing, by a clock of the test.

import assert from "node:assert/strict";
import { test } from "node:test";
import { setImmediate } from "node:timers/promises";

import { endOf } from "../src/adapters/k01/sessions.ts";
import { begin, MINUTE, pass, SECOND, troubleOf } from "./stand-in/sessions.ts";

test("a look every minute lets no session live longer", async (t) => {
  const { heard, k01, watch } = begin(t, 30 * MINUTE);
  await pass(t, 27 * MINUTE);
  assert.deepEqual([k01.calls.length, watch.state.now().kind], [27, "quiet"]);
  await pass(t, 3 * MINUTE - SECOND);
  assert.deepEqual(heard, []);
  await pass(t, SECOND);
  assert.deepEqual(heard, ["over"]);
  assert.deepEqual(new Set(k01.calls), new Set(["glance"]));
  const { length } = k01.calls;
  await pass(t, 5 * MINUTE);
  assert.equal(k01.calls.length, length);
});

test("the person learns of the end two minutes before, and can go on", async (t) => {
  const { heard, k01, watch } = begin(t, 5 * MINUTE);
  await pass(t, 3 * MINUTE + SECOND);
  const at = new Date(5 * MINUTE);
  const ending = { kind: "ending", at, isFinal: false, isGoingOn: false };
  assert.deepEqual(watch.state.now(), ending);
  k01.failing = { text: "try_again_later" };
  await watch.goOn();
  assert.deepEqual(watch.state.now(), { ...ending, trouble: troubleOf("try_again_later") });
  k01.failing = undefined;
  const work = watch.goOn();
  assert.deepEqual(watch.state.now(), { ...ending, isGoingOn: true });
  await work;
  assert.equal(watch.state.now().kind, "quiet");
  // The other tabs learn of the wish and of what has come of it, also if that is nothing.
  const told = ["tells going_on", "tells changed", "tells going_on", "tells changed"];
  assert.deepEqual(heard, told);
  await pass(t, 20 * MINUTE);
  assert.equal(heard.length, 4);
});

test("a person learns within a minute what is halted, and only once", async (t) => {
  const { k01, watch } = begin(t, 30 * MINUTE);
  let changes = 0;
  watch.halted.follow(() => {
    changes += 1;
  });
  const halt = { scope: "area", area: "estonia", effect: "stop", since: new Date(0) } as const;
  k01.halted = [halt];
  await pass(t, MINUTE + SECOND);
  assert.deepEqual(watch.halted.now(), [halt]);
  k01.halted = [{ ...halt, since: new Date(500) }];
  await pass(t, 3 * MINUTE);
  assert.equal(changes, 1);
  k01.halted = [{ ...halt, effect: "read_only" }];
  await pass(t, MINUTE);
  assert.equal(watch.halted.now()[0]?.effect, "read_only");
  watch.stop();
  assert.deepEqual(watch.halted.now(), []);
});

test("while K01 goes on with a session, nothing else ends it", async (t) => {
  const { heard, k01, watch } = begin(t, 5 * MINUTE);
  k01.slowness = 12 * SECOND;
  await pass(t, 5 * MINUTE - 3 * SECOND);
  const work = watch.goOn();
  await setImmediate();
  await pass(t, 11 * SECOND);
  // The looks find no session, and the time to wait for an answer is over too.
  assert.deepEqual([watch.state.now(), heard], [{ kind: "checking" }, ["tells going_on"]]);
  await pass(t, SECOND);
  await work;
  assert.equal(watch.state.now().kind, "quiet");
  assert.deepEqual(heard, ["tells going_on", "tells changed"]);
});

test("the answer to the wish to go on can be the end", async (t) => {
  for (const text of ["sign_in", "no_connection"] as const) {
    const { heard, k01, watch } = begin(t, 5 * MINUTE);
    k01.slowness = 12 * SECOND;
    await pass(t, 5 * MINUTE - 3 * SECOND);
    const work = watch.goOn();
    await setImmediate();
    await pass(t, 11 * SECOND);
    k01.failing = { text };
    await pass(t, SECOND);
    await work;
    await pass(t, 5 * SECOND);
    assert.deepEqual(heard.toSorted(), ["over", "tells changed", "tells going_on"], text);
    t.mock.timers.reset();
  }
});

test("news that come during a look lead to another one", async (t) => {
  const { heard, k01, watch } = begin(t, 5 * MINUTE);
  k01.failing = { text: "sign_in" };
  watch.wake();
  watch.wake();
  // Somebody has signed in again since the application asked.
  k01.failing = undefined;
  k01.unseen = 1;
  await setImmediate();
  assert.deepEqual([k01.calls, heard], [["glance", "glance"], []]);
  assert.equal(watch.glimpse.now()?.count?.unseen, 1);
});

test("nobody can do anything about the end after eight hours", async (t) => {
  const { heard, k01, watch } = begin(t, 480 * MINUTE);
  k01.unusedUntil = 490 * MINUTE;
  t.mock.timers.setTime(478 * MINUTE + SECOND);
  await pass(t, SECOND);
  const state = watch.state.now();
  assert.ok(state.kind === "ending" && state.isFinal);
  await pass(t, 2 * MINUTE);
  assert.deepEqual(heard, ["over"]);
});

test("whoever works in another tab is not told that the session ends", async (t) => {
  const { heard, k01, watch } = begin(t, 5 * MINUTE);
  const kinds: string[] = [];
  watch.state.follow(() => kinds.push(watch.state.now().kind));
  await pass(t, 2 * MINUTE + 30 * SECOND);
  k01.unusedUntil = 10 * MINUTE;
  await pass(t, 5 * MINUTE);
  assert.deepEqual(new Set(kinds), new Set(["quiet"]));
  await pass(t, MINUTE);
  assert.equal(watch.state.now().kind, "ending");
  k01.unusedUntil = 20 * MINUTE;
  await pass(t, 10 * SECOND);
  assert.deepEqual([watch.state.now().kind, heard], ["quiet", []]);
});

test("a K01 that says nothing keeps nobody from the end", async (t) => {
  const { heard, k01, watch } = begin(t, 5 * MINUTE);
  k01.failing = {};
  await pass(t, 3 * MINUTE + 15 * SECOND);
  assert.equal(watch.state.now().kind, "ending");
  await pass(t, MINUTE + 45 * SECOND);
  assert.deepEqual([watch.state.now().kind, heard], ["checking", []]);
  await pass(t, 5 * SECOND);
  assert.deepEqual(heard, ["over"]);
});

test("a look that does not work is no look that has found nothing", async (t) => {
  const { heard, k01, watch } = begin(t, 5 * MINUTE);
  k01.unseen = 2;
  await pass(t, MINUTE);
  assert.deepEqual(watch.glimpse.now()?.count, { unseen: 2, elsewhere: [] });
  k01.failing = { text: "no_connection" };
  await pass(t, MINUTE);
  assert.deepEqual(watch.glimpse.now(), { count: undefined, asked: new Date(2 * MINUTE) });
  await pass(t, 3 * MINUTE + 5 * SECOND);
  assert.deepEqual(heard, ["over"]);
});

test("after a sleep nothing can be seen until K01 has said that the session goes on", async (t) => {
  for (const [unusedUntil, state, expected] of [
    [120 * MINUTE, "quiet", []],
    [30 * MINUTE, "quiet", ["over"]],
  ] as const) {
    const { heard, k01, watch } = begin(t, 30 * MINUTE);
    k01.unusedUntil = unusedUntil;
    // The timers have stood still.
    t.mock.timers.setTime(60 * MINUTE - SECOND);
    watch.wake();
    assert.equal(watch.state.now().kind, "checking");
    await setImmediate();
    assert.deepEqual([watch.state.now().kind, heard], [state, expected]);
    watch.stop();
    t.mock.timers.reset();
  }
});

test("a device that has no connection yet after a sleep has five seconds for it", async (t) => {
  for (const isBackInTime of [true, false]) {
    const { heard, k01, watch } = begin(t, 30 * MINUTE);
    k01.unusedUntil = 120 * MINUTE;
    k01.failing = { text: "no_connection" };
    t.mock.timers.setTime(60 * MINUTE - SECOND);
    watch.wake();
    await pass(t, 3 * SECOND);
    assert.deepEqual([watch.state.now().kind, heard], ["checking", []]);
    if (isBackInTime) {
      k01.failing = undefined;
      watch.wake();
      await setImmediate();
    }
    await pass(t, 5 * SECOND);
    assert.deepEqual(heard, isBackInTime ? [] : ["over"]);
    watch.stop();
    t.mock.timers.reset();
  }
});

test("as long as nobody knows the area, the watch looks often", async (t) => {
  for (const area of ["estonia", "latvia"]) {
    const { heard, k01, watch } = begin(t, 30 * MINUTE);
    k01.failing = { text: "no_connection" };
    const work = watch.changeArea(() => k01.choose());
    assert.equal(watch.area.state.now(), "changing");
    await work;
    await pass(t, 20 * SECOND);
    const looks = k01.calls.length;
    assert.deepEqual([looks, watch.area.state.now()], [4, "unknown"]);
    k01.failing = undefined;
    k01.area = area;
    await pass(t, 10 * SECOND);
    const isSame = area === "estonia";
    assert.equal(heard.includes("changed"), !isSame);
    assert.equal(watch.area.isKnown(), isSame);
    await pass(t, 50 * SECOND);
    assert.equal(k01.calls.length, looks + 1);
    t.mock.timers.reset();
  }
});

test("a refusal leaves the area as known as it was before", async (t) => {
  const { k01, watch } = begin(t, 30 * MINUTE);
  const refused = (): Promise<never> => Promise.reject(troubleOf("paused"));
  await watch.changeArea(refused);
  assert.deepEqual([k01.calls, watch.area.state.now()], [["glance"], "known"]);
  await setImmediate();
  k01.failing = { text: "no_connection" };
  await watch.changeArea(() => k01.choose());
  await watch.changeArea(refused);
  assert.equal(watch.area.state.now(), "unknown");
  k01.failing = undefined;
  await pass(t, 10 * SECOND);
  assert.equal(watch.area.state.now(), "known");
});

test("while K01 changes the area, no look says that it is known", async (t) => {
  const { k01, watch } = begin(t, 30 * MINUTE);
  const answer = Promise.withResolvers<never>();
  const work = watch.changeArea(() => answer.promise);
  watch.wake();
  await setImmediate();
  assert.deepEqual([k01.calls, watch.area.state.now()], [["glance"], "changing"]);
  answer.reject(troubleOf("try_again_later"));
  await work;
  assert.equal(watch.area.state.now(), "known");
});

test("news of another tab leave the area open until K01 has named it", async (t) => {
  const { watch } = begin(t, 30 * MINUTE);
  watch.hear("going_on");
  assert.equal(watch.area.state.now(), "known");
  watch.hear("changed");
  assert.equal(watch.area.state.now(), "unknown");
  await setImmediate();
  assert.equal(watch.area.state.now(), "known");
});

test("after a refusal the page stays although the person is in another area", async (t) => {
  const { heard, k01, watch } = begin(t, 30 * MINUTE);
  const refusal = troubleOf("not_allowed");
  assert.equal(await watch.explain(refusal), refusal);
  k01.area = "latvia";
  const { text } = await watch.explain(troubleOf("paused"));
  assert.equal(text, "paused");
  assert.equal(watch.elsewhere.now(), undefined);
  const told = await watch.explain(refusal);
  assert.deepEqual([told.text, told.reference], ["other_area", refusal.reference]);
  await pass(t, 3 * MINUTE);
  assert.equal(heard.length, 0);
  assert.deepEqual([watch.elsewhere.now(), watch.area.isKnown()], ["latvia", false]);
  const trouble = await watch.changeArea(() => {
    k01.area = "estonia";
    return Promise.resolve(k01.session);
  });
  await pass(t, SECOND);
  assert.deepEqual([trouble, watch.elsewhere.now()], [undefined, undefined]);
  assert.ok(watch.area.isKnown() && !heard.includes("changed"));
  // From then on another area is what it always is: the application begins anew for it.
  k01.area = "latvia";
  await pass(t, 2 * MINUTE);
  assert.equal(heard.at(-1), "changed");
});

test("the person can go on in the other area, or go back in vain", async (t) => {
  const { heard, k01, watch } = begin(t, 30 * MINUTE);
  k01.area = "latvia";
  await watch.explain(troubleOf("check_input"));
  const refused = await watch.changeArea(() => Promise.reject(troubleOf("try_again_later")));
  await pass(t, MINUTE);
  assert.deepEqual([refused?.text, watch.elsewhere.now()], ["try_again_later", "latvia"]);
  assert.ok(!heard.includes("changed"));
  watch.goOnElsewhere();
  assert.deepEqual([heard.at(-1), watch.elsewhere.now()], ["changed", undefined]);
});

test("without an answer about the area a refusal stays a refusal", async (t) => {
  const { k01, watch } = begin(t, 30 * MINUTE);
  k01.failing = { text: "try_again_later" };
  const refusal = troubleOf("not_allowed");
  assert.equal(await watch.explain(refusal), refusal);
});

test("a session of somebody else is no session that goes on", async (t) => {
  const { heard, k01, watch } = begin(t, 5 * MINUTE);
  k01.person = "p-2";
  watch.wake();
  await setImmediate();
  assert.deepEqual([heard, watch.glimpse.now()], [["changed"], undefined]);
});

test("the end follows the clock of K01, whatever the one of the device says", () => {
  const sent = { now: "2026-12-31T10:00:00.000Z", ends: "2026-12-31T18:00:00.000Z" };
  const soon = endOf({ ...sent, unused_until: "2026-12-31T10:05:00.000Z" }, 7 * SECOND);
  assert.deepEqual(soon, { at: new Date(5 * MINUTE + 7 * SECOND), isFinal: false });
  assert.equal(endOf({ ...sent, unused_until: sent.ends }, 0).isFinal, true);
});
