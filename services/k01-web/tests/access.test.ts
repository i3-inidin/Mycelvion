// Tests how people come into the application and out of it.

import assert from "node:assert/strict";
import { test } from "node:test";

import { Access, type Session, type Tab } from "../src/domain/access/access.ts";
import { Trouble, type TroubleText } from "../src/domain/trouble.ts";

const SESSION: Session = { area: "estonia", areas: ["estonia", "latvia"] };
const SIGN_IN = "/sign-in?return_to=/conversations/1";

/** What K01 refuses at the moment, by the text that the person reads. */
interface Refusals {
  current?: TroubleText;
  end?: TroubleText;
}

/** A tab that only keeps what the application does with it. */
class FakeTab implements Tab {
  readonly visited: string[] = [];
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
}

test("whoever has a session is in", async () => {
  const { access, tab } = open({});
  assert.deepEqual(access.state.now(), { kind: "starting" });
  await access.enter();
  assert.deepEqual(access.state.now(), { kind: "signed_in", session: SESSION });
  assert.deepEqual(tab.visited, []);
});

test("whoever has none is led to the sign-in, but only once", async () => {
  const refusals: Refusals = { current: "sign_in" };
  const { access, tab } = open(refusals);
  await access.enter();
  assert.deepEqual(tab.visited, [SIGN_IN]);
  await access.enter();
  assert.deepEqual(access.state.now(), { kind: "signed_out", why: "no_session" });
  assert.deepEqual(tab.visited, [SIGN_IN]);
  access.signIn();
  assert.deepEqual(tab.visited, [SIGN_IN, SIGN_IN]);
});

test("the end of a session leads to the sign-in again", async () => {
  const refusals: Refusals = { current: "sign_in" };
  const { access, tab } = open(refusals);
  await access.enter();
  delete refusals.current;
  await access.enter();
  assert.equal(access.state.now().kind, "signed_in");
  refusals.current = "sign_in";
  await access.enter();
  assert.deepEqual(tab.visited, [SIGN_IN, SIGN_IN]);
});

test("an error is not taken for a missing session", async () => {
  const refusals: Refusals = { current: "paused" };
  const { access, tab } = open(refusals);
  await access.enter();
  const state = access.state.now();
  assert.equal(state.kind === "failed" && state.trouble.text, "paused");
  assert.deepEqual(tab.visited, []);
  delete refusals.current;
  await access.enter();
  assert.equal(access.state.now().kind, "signed_in");
});

test("whoever signs out is out, also when the session has ended before", async () => {
  const cases: readonly Refusals[] = [{}, { end: "sign_in" }];
  for (const refusals of cases) {
    const { access, tab } = open(refusals);
    await access.enter();
    await access.signOut();
    assert.deepEqual(access.state.now(), { kind: "signed_out", why: "left" });
    assert.deepEqual(tab.visited, []);
  }
});

test("whoever cannot sign out learns that they are still in", async () => {
  const refusals: Refusals = { end: "no_connection" };
  const { access } = open(refusals);
  await access.enter();
  await access.signOut();
  const state = access.state.now();
  assert.equal(state.kind === "signed_in" && state.stillIn?.text, "no_connection");
  delete refusals.end;
  await access.signOut();
  assert.deepEqual(access.state.now(), { kind: "signed_out", why: "left" });
});

test("a fault of the program is none of the texts for people", async () => {
  const fault = new TypeError("no such thing");
  const sessions = {
    current: () => Promise.reject(fault),
    end: () => Promise.reject(fault),
    signInAddress: () => SIGN_IN,
  };
  await assert.rejects(new Access(sessions, new FakeTab()).enter(), fault);
});

/** Opens the application in a tab of its own. */
function open(refusals: Refusals): { readonly access: Access; readonly tab: FakeTab } {
  const tab = new FakeTab();
  const sessions = {
    current: () => outcome(refusals.current, SESSION),
    end: () => outcome(refusals.end, undefined),
    signInAddress: (page: string) => `/sign-in?return_to=${page}`,
  };
  return { access: new Access(sessions, tab), tab };
}

/** Returns a result, or the trouble that K01 makes instead. */
function outcome<T>(refusal: TroubleText | undefined, result: T): Promise<T> {
  return refusal === undefined
    ? Promise.resolve(result)
    : Promise.reject(new Trouble(refusal, "run-1", new Error("refused")));
}
