// Tests how people come into the application and out of it.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";
import { setImmediate } from "node:timers/promises";

import { Access, type Session, type Sessions, type Tab } from "../src/domain/access/access.ts";
import { Trouble, type TroubleText } from "../src/domain/trouble.ts";

const SESSION: Session = {
  person: "p-1",
  area: "estonia",
  areas: ["estonia", "latvia"],
  end: { at: new Date(Date.now() + 1_800_000), isFinal: false },
};
const SIGN_IN = "/sign-in?return_to=/conversations/1";

/** What K01 refuses at the moment, by the text that the person reads. */
interface Refusals {
  current?: TroubleText;
  glance?: TroubleText;
  end?: TroubleText;
}

/** A tab that only keeps what the application does with it. */
class FakeTab implements Tab {
  readonly visited: string[] = [];
  told = 0;
  #begun = false;

  page(): string {
    return "/conversations/1";
  }

  leaveFor(address: string): void {
    this.visited.push(address);
  }

  hasBegunSignIn(): boolean {
    return this.#begun;
  }

  keepSignIn(begun: boolean): void {
    this.#begun = begun;
  }

  tellOthers(): void {
    this.told += 1;
  }
}

test("whoever has a session is in", async (t) => {
  const { access, tab } = open(t, {});
  assert.deepEqual(access.state.now(), { kind: "starting" });
  await access.enter();
  assert.deepEqual(access.state.now(), { kind: "signed_in", session: SESSION });
  assert.deepEqual(tab.visited, []);
});

test("whoever has none is led to the sign-in, but only once", async (t) => {
  const refusals: Refusals = { current: "sign_in" };
  const { access, tab } = open(t, refusals);
  await access.enter();
  assert.deepEqual(tab.visited, [SIGN_IN]);
  await access.enter();
  assert.deepEqual(access.state.now(), { kind: "signed_out", why: "no_session" });
  assert.deepEqual(tab.visited, [SIGN_IN]);
  access.signIn();
  assert.deepEqual(tab.visited, [SIGN_IN, SIGN_IN]);
});

test("the end of a session leads to the sign-in again", async (t) => {
  const refusals: Refusals = { current: "sign_in" };
  const { access, tab } = open(t, refusals);
  await access.enter();
  delete refusals.current;
  await access.enter();
  assert.equal(access.state.now().kind, "signed_in");
  refusals.current = "sign_in";
  await access.enter();
  assert.deepEqual(tab.visited, [SIGN_IN, SIGN_IN]);
});

test("an error is not taken for a missing session", async (t) => {
  const refusals: Refusals = { current: "paused" };
  const { access, tab } = open(t, refusals);
  await access.enter();
  const state = access.state.now();
  assert.equal(state.kind === "failed" && state.trouble.text, "paused");
  assert.deepEqual(tab.visited, []);
  delete refusals.current;
  await access.enter();
  assert.equal(access.state.now().kind, "signed_in");
});

test("whoever signs out is out, also when the session has ended before", async (t) => {
  const cases: readonly Refusals[] = [{}, { end: "sign_in" }];
  for (const refusals of cases) {
    const { access, tab } = open(t, refusals);
    await access.enter();
    await access.signOut();
    assert.deepEqual(access.state.now(), { kind: "signed_out", why: "left" });
    assert.deepEqual([tab.visited, tab.told], [[], 1]);
  }
});

test("whoever cannot sign out learns that they are still in", async (t) => {
  const refusals: Refusals = { end: "no_connection" };
  const { access } = open(t, refusals);
  await access.enter();
  await access.signOut();
  const state = access.state.now();
  assert.equal(state.kind === "signed_in" && state.stillIn?.text, "no_connection");
  delete refusals.end;
  await access.signOut();
  assert.deepEqual(access.state.now(), { kind: "signed_out", why: "left" });
});

test("a fault of the program is none of the texts for people", async (t) => {
  const fault = new TypeError("no such thing");
  const { access, sessions } = open(t, {});
  sessions.current = () => Promise.reject(fault);
  await assert.rejects(access.enter(), fault);
});

test("a session that ends by itself leaves nothing, here and in the other tabs", async (t) => {
  const refusals: Refusals = {};
  const { access, sessions, tab } = open(t, refusals);
  const ended: string[] = [];
  sessions.end = () => {
    ended.push("end");
    return Promise.resolve();
  };
  sessions.forget = () => {
    ended.push("forget");
  };
  await access.enter();
  refusals.glance = "sign_in";
  access.watch.wake();
  await setImmediate();
  // K01 may still wait for a token that lets the session go on, so it has to end it.
  assert.deepEqual(access.state.now(), { kind: "signed_out", why: "ended" });
  assert.deepEqual([ended, tab.visited, tab.told], [["end", "forget"], [], 1]);
});

test("a page says that a session is over only when K01 has confirmed it", async (t) => {
  const refusals: Refusals = {};
  const { access, tab } = open(t, refusals);
  await access.enter();
  Object.assign(refusals, { glance: "sign_in", end: "no_connection" });
  const seen: string[] = [];
  access.state.follow(() => seen.push(access.state.now().kind));
  access.watch.wake();
  await setImmediate();
  assert.deepEqual(seen, ["leaving", "signed_out"]);
  const state = access.state.now();
  assert.ok(state.kind === "signed_out" && state.why === "unconfirmed");
  assert.deepEqual([state.trouble?.text, tab.told], ["no_connection", 1]);
});

test("a session that K01 does not end for this page is another one", async (t) => {
  const refusals: Refusals = {};
  const { access } = open(t, refusals);
  await access.enter();
  Object.assign(refusals, { glance: "sign_in", end: "reload" });
  access.watch.wake();
  await setImmediate();
  assert.deepEqual(access.state.now(), { kind: "signed_in", session: SESSION });
});

test("the other tabs hear of a sign-in", async (t) => {
  const { access, tab } = open(t, {});
  access.signIn();
  await access.enter();
  assert.equal(tab.told, 1);
  await access.enter();
  assert.equal(tab.told, 1);
});

test("a session that belongs to somebody else now is another one", async (t) => {
  const { access, sessions, tab } = open(t, {});
  await access.enter();
  const session = { ...SESSION, person: "p-2" };
  sessions.current = () => Promise.resolve(session);
  sessions.glance = () => Promise.resolve({ session, count: { unseen: 0, elsewhere: [] } });
  const seen: string[] = [];
  access.state.follow(() => seen.push(access.state.now().kind));
  access.watch.wake();
  await setImmediate();
  // Between the two, nothing of the first one is there.
  assert.deepEqual(seen, ["starting", "signed_in"]);
  assert.deepEqual([access.state.now(), tab.told], [{ kind: "signed_in", session }, 0]);
});

/** What a test has of an open application. */
interface Opened {
  readonly access: Access;
  readonly sessions: Sessions;
  readonly tab: FakeTab;
}

/** Opens the application in a tab of its own. */
function open(t: TestContext, refusals: Refusals): Opened {
  const tab = new FakeTab();
  const sessions: Sessions = {
    current: () => outcome(refusals.current, SESSION),
    glance: () =>
      outcome(refusals.glance, { session: SESSION, count: { unseen: 0, elsewhere: [] } }),
    goOn: () => outcome(undefined, SESSION),
    end: () => outcome(refusals.end, undefined),
    forget: () => undefined,
    signInAddress: (page: string) => `/sign-in?return_to=${page}`,
  };
  const access = new Access(sessions, tab);
  t.after(() => {
    access.watch.stop();
  });
  return { access, sessions, tab };
}

/** Returns a result, or the trouble that K01 makes instead. */
function outcome<T>(refusal: TroubleText | undefined, result: T): Promise<T> {
  return refusal === undefined
    ? Promise.resolve(result)
    : Promise.reject(new Trouble(refusal, "run-1", new Error("refused")));
}
