// Tests over which connection to an IDM a person signs in, from one page load to the next.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";

import { SignIn } from "../src/domain/access/sign-in.ts";
import { FakeTab, open, type Opened, type Refusals, SIGN_IN } from "./stand-in/tab.ts";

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
  const { access, tab: signedIn } = await tab.load({});
  assert.equal(access.state.now().kind, "signed_in");
  await access.signOut();
  access.signIn();
  assert.deepEqual(signedIn.visited, [PARTNERS]);
});

test("a link changes nothing for somebody who is signed in", async (t) => {
  const tab = new LoadedTab(t);
  await tab.load({ current: "sign_in" }, "partners");
  await tab.load({});
  const { access, tab: signedIn } = await tab.load({}, "others");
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

test("whoever signs in over the first connection comes back to that one", async (t) => {
  const tab = new LoadedTab(t);
  assert.deepEqual((await tab.load({ current: "sign_in" })).tab.visited, [SIGN_IN]);
  const { access, tab: signedIn } = await tab.load({}, "partners");
  await access.signOut();
  access.signIn();
  assert.deepEqual(signedIn.visited, [SIGN_IN]);
});

test("a browser that keeps nothing leads nobody in a circle", () => {
  const signIn = new SignIn(undefined, "partners");
  assert.equal(signIn.hasBegun, true);
  signIn.fail();
  signIn.succeed();
  assert.equal(signIn.hasBegun, true);
});
