// Tests how people come into the application and out of it.

import assert from "node:assert/strict";
import { test } from "node:test";
import { setImmediate } from "node:timers/promises";

import { Trouble } from "../src/domain/trouble.ts";
import { open, type Refusals, SESSION, SIGN_IN } from "./stand-in/tab.ts";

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
    assert.deepEqual([tab.visited, tab.told], [[], ["changed"]]);
  }
});

test("whoever cannot sign out learns that they are still in", async (t) => {
  const refusals: Refusals = { end: "no_connection" };
  const { access } = open(t, refusals);
  await access.enter();
  await access.signOut();
  await setImmediate();
  const state = access.state.now();
  assert.equal(state.kind === "signed_in" && state.notOut?.text, "no_connection");
  assert.equal(access.watch.area.isKnown(), true);
  delete refusals.end;
  await access.signOut();
  assert.deepEqual(access.state.now(), { kind: "signed_out", why: "left" });
});

test("nobody says that a person is still in before K01 has named the session again", async (t) => {
  const refusals: Refusals = { end: "no_connection", glance: "no_connection" };
  const { access } = open(t, refusals);
  await access.enter();
  await access.signOut();
  refusals.end = "try_again_later";
  await access.signOut();
  await setImmediate();
  const state = access.state.now();
  assert.equal(state.kind === "signed_in" && state.notOut?.text, "try_again_later");
  // The refusal is about the second wish only. The first one may have ended the session.
  assert.equal(access.watch.area.isKnown(), false);
  delete refusals.end;
  refusals.glance = "sign_in";
  access.comeBack();
  await setImmediate();
  assert.deepEqual(access.state.now(), { kind: "signed_out", why: "ended" });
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
  sessions.endIfOver = () => {
    ended.push("end if over");
    return Promise.resolve(true);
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
  assert.deepEqual([ended, tab.visited, tab.told], [["end if over", "forget"], [], ["changed"]]);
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
  assert.deepEqual([state.trouble?.text, tab.told], ["no_connection", ["changed"]]);
});

test("a page that takes a session for over does not end one that goes on", async (t) => {
  const refusals: Refusals = {};
  const { access, tab } = open(t, refusals);
  await access.enter();
  Object.assign(refusals, { glance: "sign_in", goesOn: true });
  const seen: string[] = [];
  access.state.follow(() => seen.push(access.state.now().kind));
  access.watch.wake();
  await setImmediate();
  // Between the two, nothing is there of what was on the page.
  assert.deepEqual(seen, ["leaving", "signed_in"]);
  assert.deepEqual(access.state.now(), { kind: "signed_in", session: SESSION });
  assert.deepEqual([tab.visited, tab.told], [[], []]);
});

test("a session that goes on and cannot be opened may still be open", async (t) => {
  const refusals: Refusals = {};
  const { access } = open(t, refusals);
  await access.enter();
  Object.assign(refusals, { current: "no_connection", glance: "sign_in", goesOn: true });
  access.watch.wake();
  await setImmediate();
  const state = access.state.now();
  assert.ok(state.kind === "signed_out" && state.why === "unconfirmed");
  assert.equal(state.trouble?.text, "no_connection");
  // Without a session after all, the page says so and leads nobody anywhere.
  refusals.current = "sign_in";
  await access.endAgain();
  assert.deepEqual(access.state.now(), { kind: "signed_out", why: "ended" });
});

test("an answer that nobody understands does not confirm the end", async (t) => {
  const refusals: Refusals = {};
  const { access, tab } = open(t, refusals);
  await access.enter();
  Object.assign(refusals, { current: "sign_in", glance: "sign_in", end: "reload" });
  access.watch.wake();
  await setImmediate();
  const state = access.state.now();
  assert.equal(state.kind === "signed_out" && state.why, "unconfirmed");
  assert.deepEqual(tab.visited, []);
});

test("an end that K01 has not confirmed is tried again when the connection is back", async (t) => {
  const refusals: Refusals = {};
  const { access, sessions, tab } = open(t, refusals);
  let forgotten = 0;
  sessions.forget = () => {
    forgotten += 1;
  };
  await access.enter();
  Object.assign(refusals, { glance: "sign_in", end: "no_connection" });
  access.watch.wake();
  await setImmediate();
  // Without the proof of the session nobody could end it any more.
  assert.equal(forgotten, 0);
  refusals.end = "try_again_later";
  access.comeBack();
  await setImmediate();
  const state = access.state.now();
  assert.ok(state.kind === "signed_out" && state.why === "unconfirmed");
  assert.deepEqual([state.trouble?.text, tab.told], ["try_again_later", ["changed"]]);
  delete refusals.end;
  access.comeBack();
  await setImmediate();
  assert.deepEqual(access.state.now(), { kind: "signed_out", why: "ended" });
  assert.deepEqual([forgotten, tab.told], [1, ["changed", "changed"]]);
});

test("a page that tries again finds the session that goes on in another tab", async (t) => {
  for (const reason of ["news", "connection"] as const) {
    const refusals: Refusals = {};
    const { access } = open(t, refusals);
    await access.enter();
    Object.assign(refusals, { glance: "sign_in", end: "no_connection" });
    access.watch.wake();
    await setImmediate();
    delete refusals.end;
    refusals.goesOn = true;
    if (reason === "news") {
      access.hear("changed");
    } else {
      access.comeBack();
    }
    await setImmediate();
    assert.deepEqual(access.state.now(), { kind: "signed_in", session: SESSION }, reason);
  }
});

test("whoever signs out while the session ends does not come back", async (t) => {
  for (const late of ["failure", "success"] as const) {
    const refusals: Refusals = {};
    const { access, sessions, tab } = open(t, refusals);
    await access.enter();
    const settle = Promise.withResolvers<undefined>();
    sessions.end = () => settle.promise;
    const work = access.signOut();
    refusals.glance = "sign_in";
    access.watch.wake();
    await setImmediate();
    const over = { kind: "signed_out", why: "ended" };
    assert.deepEqual(access.state.now(), over);
    if (late === "failure") {
      settle.reject(new Trouble("no_connection", undefined, new Error("no answer")));
    } else {
      settle.resolve(undefined);
    }
    await work;
    assert.deepEqual([access.state.now(), tab.told], [over, ["changed"]], late);
  }
});

test("a page without a session finds the one of a sign-in in another tab", async (t) => {
  const refusals: Refusals = {};
  const { access, tab } = open(t, refusals);
  await access.enter();
  await access.signOut();
  refusals.current = "sign_in";
  access.hear("changed");
  await setImmediate();
  // Other tabs may tell anything: nobody is led to a sign-in because of that.
  assert.deepEqual(access.state.now(), { kind: "signed_out", why: "left" });
  delete refusals.current;
  access.hear("going_on");
  await setImmediate();
  assert.equal(access.state.now().kind, "signed_out");
  access.hear("changed");
  await setImmediate();
  assert.deepEqual(access.state.now(), { kind: "signed_in", session: SESSION });
  assert.deepEqual([tab.visited, tab.told], [[], ["changed"]]);
});

test("the application begins anew in another area, and the other tabs hear of it", async (t) => {
  const { access, sessions, tab } = open(t, {});
  await access.enter();
  const session = { ...SESSION, area: "latvia" };
  sessions.current = () => Promise.resolve(session);
  const seen: string[] = [];
  access.state.follow(() => seen.push(access.state.now().kind));
  assert.equal(await access.chooseArea("latvia"), undefined);
  await setImmediate();
  assert.deepEqual(seen, ["starting", "signed_in"]);
  assert.deepEqual(access.state.now(), { kind: "signed_in", session });
  assert.deepEqual(tab.told, ["going_on", "changed"]);
});

test("whoever cannot go to another area stays, unless the session is over", async (t) => {
  const { access } = open(t, { choose: "paused" });
  await access.enter();
  assert.equal((await access.chooseArea("latvia"))?.text, "paused");
  assert.deepEqual(access.state.now(), { kind: "signed_in", session: SESSION });
  const gone = open(t, { choose: "sign_in" });
  await gone.access.enter();
  await gone.access.chooseArea("latvia");
  await setImmediate();
  assert.deepEqual(gone.access.state.now(), { kind: "signed_out", why: "ended" });
});

test("without an answer the next look says in which area the person is", async (t) => {
  for (const area of ["estonia", "latvia"]) {
    const refusals: Refusals = { choose: "no_connection" };
    const { access, sessions } = open(t, refusals);
    await access.enter();
    refusals.glance = "no_connection";
    assert.equal((await access.chooseArea("latvia"))?.text, "no_connection");
    await setImmediate();
    assert.equal(access.watch.area.state.now(), "unknown");
    const session = { ...SESSION, area };
    sessions.current = () => Promise.resolve(session);
    sessions.glance = () => Promise.resolve({ session, count: { unseen: 0, elsewhere: [] } });
    const seen: string[] = [];
    access.state.follow(() => seen.push(access.state.now().kind));
    access.comeBack();
    await setImmediate();
    assert.equal(access.watch.area.state.now(), "known");
    assert.deepEqual(access.state.now(), { kind: "signed_in", session });
    assert.deepEqual(seen, area === "estonia" ? [] : ["starting", "signed_in"]);
  }
});

test("the other tabs hear of a sign-in", async (t) => {
  const { access, tab } = open(t, {});
  access.signIn();
  await access.enter();
  assert.deepEqual(tab.told, ["changed"]);
  await access.enter();
  assert.deepEqual(tab.told, ["changed"]);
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
  assert.deepEqual([access.state.now(), tab.told], [{ kind: "signed_in", session }, []]);
});
