// Tests over which connection to an IDM a person signs in, from one page load to the next.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";
import { setImmediate } from "node:timers/promises";

import { SignIn } from "../src/domain/access/sign-in.ts";
import { FakeTab, open, type Opened, type Refusals, SESSION, SIGN_IN } from "./stand-in/tab.ts";

const PARTNERS = `${SIGN_IN}&connection=partners`;

/** One tab, in which the application is loaded several times. */
class LoadedTab {
  readonly #kept = new Map<string, string>();
  readonly #t: TestContext;

  constructor(t: TestContext) {
    this.#t = t;
  }

  /** Loads the application, as a link does that can name a connection. */
  async load(refusals: Refusals, link?: string): Promise<Opened> {
    const opened = open(this.#t, refusals, new FakeTab(this.#kept, link));
    await opened.access.enter();
    return opened;
  }
}

test("a link leads to its connection, and the person comes back to it later", async (t) => {
  const tab = new LoadedTab(t);
  assert.deepEqual((await tab.load({ current: "sign_in" }, "partners")).tab.visited, [PARTNERS]);
  const { access, tab: signedIn } = await tab.load({ connection: "partners" });
  assert.equal(access.state.now().kind, "signed_in");
  await access.signOut();
  access.signIn();
  assert.deepEqual(signedIn.visited, [PARTNERS]);
});

test("a link on a page changes nothing for somebody who is signed in", async (t) => {
  const tab = new LoadedTab(t);
  const { access, tab: signedIn } = await tab.load({ connection: "partners" }, "others");
  assert.equal(access.state.now().kind, "signed_in");
  await access.signOut();
  access.signIn();
  assert.deepEqual(signedIn.visited, [PARTNERS]);
});

test("without a session the choice of a link stays, whatever happens in between", async (t) => {
  const tab = new LoadedTab(t);
  await tab.load({ current: "sign_in" }, "partners");
  const back = await tab.load({ current: "sign_in" });
  assert.deepEqual(back.access.state.now(), { kind: "signed_out", why: "no_session" });
  // The person loads the page again, which begins a sign-in: never the first one without a word.
  assert.deepEqual((await tab.load({ current: "sign_in" })).tab.visited, [PARTNERS]);
});

test("after a connection that does not exist, the button takes the new one", async (t) => {
  const tab = new LoadedTab(t);
  await tab.load({ current: "sign_in" }, "partnres");
  const { access, tab: again } = await tab.load({ current: "sign_in" }, "partners");
  assert.deepEqual(access.state.now(), { kind: "signed_out", why: "no_session" });
  access.signIn();
  assert.deepEqual(again.visited, [PARTNERS]);
});

test("only K01 says over which connection somebody has signed in", async (t) => {
  // The link is wrong, or its IDM does not know the person. They sign in over the first one.
  for (const link of ["partnres", "partners"]) {
    const tab = new LoadedTab(t);
    await tab.load({ current: "sign_in" }, link);
    const { access, tab: signedIn } = await tab.load({});
    await access.signOut();
    access.signIn();
    assert.deepEqual(signedIn.visited, [SIGN_IN]);
  }
});

test("a sign-in in another tab counts for this one too", async (t) => {
  const refusals: Refusals = { connection: "partners" };
  const { access, sessions, tab } = open(t, refusals);
  await access.enter();
  t.mock.method(sessions, "glance", () =>
    Promise.resolve({ session: SESSION, count: { unseen: 0, elsewhere: [] } }),
  );
  access.hear("changed");
  await setImmediate();
  assert.equal(access.state.now().kind, "signed_in");
  await access.signOut();
  access.signIn();
  assert.deepEqual(tab.visited, [SIGN_IN]);
});

test("a tab that can keep nothing leads people only where they want to go", async (t) => {
  const tab = new FakeTab(new Map(), "partners");
  t.mock.method(tab.memory, "keep", () => undefined);
  const { access } = open(t, { current: "sign_in" }, tab);
  await access.enter();
  assert.deepEqual(access.state.now(), { kind: "signed_out", why: "no_session" });
  assert.deepEqual(tab.visited, []);
  access.signIn();
  assert.deepEqual(tab.visited, [PARTNERS]);
});

test("a browser that keeps nothing leads nobody in a circle", () => {
  const signIn = new SignIn(undefined, "partners");
  assert.equal(signIn.hasBegun, true);
  signIn.fail();
  signIn.succeed("partners");
  assert.equal(signIn.hasBegun, true);
  assert.equal(signIn.mayLead(), false);
});
