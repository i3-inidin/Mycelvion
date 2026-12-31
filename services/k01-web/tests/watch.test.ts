// Tests how a session is watched while the person does nothing, by a clock of the test.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";
import { setImmediate } from "node:timers/promises";

import { endOf } from "../src/adapters/k01/sessions.ts";
import type { Glance, Session, Sessions } from "../src/domain/access/access.ts";
import { Watch } from "../src/domain/access/watch.ts";
import { Trouble, type TroubleText } from "../src/domain/trouble.ts";

const SECOND = 1_000;
const MINUTE = 60 * SECOND;

/** A K01 with one session. Everything that it answers follows from its times. */
class FakeSessions implements Sessions {
  readonly calls: string[] = [];
  person = "p-1";
  unusedUntil: number;
  ends = 480 * MINUTE;
  unseen = 0;
  /** How long K01 needs to go on with a session. */
  slowness = 0;
  /** What does not work at the moment. Without a text, no answer comes at all. */
  failing: { readonly text?: TroubleText } | undefined;

  constructor(unusedUntil: number) {
    this.unusedUntil = unusedUntil;
  }

  get session(): Session {
    const at = Math.min(this.unusedUntil, this.ends);
    const end = { at: new Date(at), isFinal: at === this.ends };
    return { person: this.person, area: "estonia", areas: ["estonia"], end };
  }

  current(): Promise<Session> {
    return this.#answer("current", () => this.session);
  }

  glance(): Promise<Glance> {
    return this.#answer("glance", () => ({
      session: this.session,
      count: { unseen: this.unseen, elsewhere: [] },
    }));
  }

  async goOn(): Promise<Session> {
    const asked = Date.now();
    await this.#answer("go on", () => undefined);
    if (this.slowness > 0) {
      await new Promise((resolve) => setTimeout(resolve, this.slowness));
    }
    // Whatever goes wrong meanwhile counts too, but not that the time is over.
    if (this.failing?.text !== undefined) {
      throw troubleOf(this.failing.text);
    }
    this.unusedUntil = asked + 30 * MINUTE;
    return this.session;
  }

  end(): Promise<void> {
    return this.#answer("end", () => undefined);
  }

  forget(): void {
    this.calls.push("forget");
  }

  signInAddress(): string {
    return "/sign-in";
  }

  #answer<T>(call: string, answer: () => T): Promise<T> {
    this.calls.push(call);
    if (this.failing !== undefined) {
      const { text } = this.failing;
      return text === undefined ? new Promise<T>(() => undefined) : Promise.reject(troubleOf(text));
    }
    if (Date.now() >= this.session.end.at.getTime()) {
      return Promise.reject(troubleOf("sign_in"));
    }
    return Promise.resolve(answer());
  }
}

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
  assert.deepEqual([watch.state.now(), heard], [{ kind: "quiet" }, ["goes on"]]);
  await pass(t, 20 * MINUTE);
  assert.deepEqual(heard, ["goes on"]);
});

test("while K01 goes on with a session, nothing else ends it", async (t) => {
  const { heard, k01, watch } = begin(t, 5 * MINUTE);
  k01.slowness = 12 * SECOND;
  await pass(t, 5 * MINUTE - 3 * SECOND);
  const work = watch.goOn();
  await setImmediate();
  await pass(t, 11 * SECOND);
  // The looks find no session, and the time to wait for an answer is over too.
  assert.deepEqual([watch.state.now(), heard], [{ kind: "checking" }, []]);
  await pass(t, SECOND);
  await work;
  assert.deepEqual([watch.state.now(), heard], [{ kind: "quiet" }, ["goes on"]]);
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
    assert.deepEqual(heard, ["over"], text);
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
  await pass(t, 3 * MINUTE);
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

/** What a test has of a watch that has begun. */
interface Begun {
  /** What the watch has reported. */
  readonly heard: string[];
  readonly k01: FakeSessions;
  readonly watch: Watch;
}

/** Begins to watch over a session at the time 0. */
function begin(t: TestContext, unusedUntil: number): Begun {
  t.mock.timers.enable({ apis: ["setTimeout", "Date"], now: 0 });
  const heard: string[] = [];
  const k01 = new FakeSessions(unusedUntil);
  const watch = new Watch(k01, {
    over: () => heard.push("over"),
    changed: () => heard.push("changed"),
    goesOn: () => heard.push("goes on"),
  });
  watch.begin(k01.session);
  return { heard, k01, watch };
}

/** Lets time pass, second by second, so that every answer comes in its time. */
async function pass(t: TestContext, milliseconds: number): Promise<void> {
  for (let gone = 0; gone < milliseconds; gone += SECOND) {
    t.mock.timers.tick(SECOND);
    await setImmediate();
  }
}

function troubleOf(text: TroubleText): Trouble {
  return new Trouble(text, "run-1", new Error("refused"));
}
