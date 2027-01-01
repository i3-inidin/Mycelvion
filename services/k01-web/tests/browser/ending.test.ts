// What a person sees when their session comes to its end, and what the application does in between.

import assert from "node:assert/strict";
import { test } from "node:test";

import type { Page } from "playwright-core";

import type { Message } from "../../src/adapters/k01/generated/k01.api.v1.ts";
import { assertAccessible } from "./accessibility.ts";
import { alert, heading, HOME, inFocus } from "./sight.ts";
import { goOnAtIdm, visitSignedIn } from "./visit.ts";

const DRAFT = "When does the contract with";
const TASK: Message = {
  id: "019b7000-0000-7000-8000-000000000041",
  kind: "task",
  time: "2026-12-30T12:00:00.000Z",
  seen: false,
  title: "Check the invoice of the printer",
};

test("a person learns that their session ends and goes on with it", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  await heading(page, HOME).waitFor();
  const field = page.getByLabel("Your question");
  await field.fill(DRAFT);
  k01.unusedUntil = Date.now() + 100_000;
  await look(page);
  const note = page.getByRole("region", { name: "End of your session" });
  const said = await note.getByRole("alert").innerText();
  assert.match(await page.title(), /^Your session ends at .* · Mycelvion$/);
  assert.match(said, /Your session ends at \d\d?:\d\d\s[AP]M\./);
  assert.match(said, /what you have written and not sent/);
  await assertAccessible(page);
  k01.failing.set("continueSession", "unavailable.provider");
  const goOn = note.getByRole("button", { name: "Stay signed in" });
  await goOn.click();
  await note.getByText("This is not possible at the moment.").waitFor();
  await assertAccessible(page);
  k01.failing.clear();
  k01.slow.set("continueSession", 3_000);
  await field.focus();
  await goOn.press("Enter");
  await note.getByText("The platform is extending your session.").waitFor();
  await assertAccessible(page);
  await note.waitFor({ state: "detached" });
  await page.waitForFunction(() => document.activeElement?.tagName === "TEXTAREA");
  assert.equal(await field.inputValue(), DRAFT);
  assert.equal(await page.title(), "Mycelvion");
  assert.ok(k01.unusedUntil > Date.now() + 1_000_000);
});

test("whoever goes on in the last moment keeps everything, however long it takes", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  const field = page.getByLabel("Your question");
  await field.fill(DRAFT);
  k01.slow.set("continueSession", 8_000);
  k01.unusedUntil = Date.now() + 2_000;
  await look(page);
  await page.getByRole("button", { name: "Stay signed in" }).click();
  await page.getByText("One moment, please.").waitFor();
  assert.equal(await field.isVisible(), false);
  await assertAccessible(page);
  await field.waitFor();
  assert.equal(await field.inputValue(), DRAFT);
  assert.ok(!k01.called.includes("signOut"));
  // Nobody has to look for the place at which they were before everything was hidden.
  await page.waitForFunction(() => document.activeElement?.tagName === "TEXTAREA");
});

test("whoever goes on in one tab in the last moment does so in every other one", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  await page.getByLabel("Your question").fill(DRAFT);
  const other = await page.context().newPage();
  await other.goto("/");
  await heading(other, HOME).waitFor();
  k01.slow.set("continueSession", 6_000);
  k01.unusedUntil = Date.now() + 4_000;
  await look(page);
  await look(other);
  await other.getByRole("button", { name: "Stay signed in" }).click();
  for (const each of [page, other]) {
    await each.getByText("One moment, please.").waitFor();
  }
  // Both ask K01 meanwhile, and it says that it knows of no session.
  for (const each of [page, other]) {
    await each.getByLabel("Your question").waitFor();
  }
  assert.equal(await page.getByLabel("Your question").inputValue(), DRAFT);
  await page.waitForFunction(() => document.activeElement?.tagName === "TEXTAREA");
  assert.ok(!k01.called.includes("signOut"));
  await other.close();
});

test("a page that cannot end the session at K01 says so and tries again", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  await page.getByLabel("Your question").fill(DRAFT);
  k01.failing.set("signOut", "unavailable.provider");
  k01.unusedUntil = 0;
  await look(page);
  await heading(page, "Your session may still be open").waitFor();
  assert.match(await alert(page), /This is not possible at the moment/);
  assert.equal(await page.getByRole("textbox").count(), 0);
  await assertAccessible(page);
  k01.failing.clear();
  await page.evaluate(() => window.dispatchEvent(new Event("online")));
  await heading(page, "Your session has ended").waitFor();
  assert.equal(await inFocus(page), "Your session has ended");
});

test("a page that takes a session for over goes on with it if it is not", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  await page.getByLabel("Your question").fill(DRAFT);
  // K01 still waits for a token that somebody has wanted in another tab.
  k01.failing.set("glanceAtSession", "forbidden.signed_out");
  await look(page);
  await page.waitForFunction(() => document.querySelector("textarea")?.value === "");
  await heading(page, HOME).waitFor();
  assert.ok(k01.called.includes("signOut"));
  k01.failing.clear();
  await look(page);
  await page.getByRole("button", { name: "Sign out" }).click();
  await heading(page, "You have signed out").waitFor();
});

test("whoever comes back finds nothing of a session that has ended", async (t) => {
  for (const event of ["focus", "online", "pageshow"]) {
    const { k01, page } = await visitSignedIn(t);
    await page.getByLabel("Your question").fill(DRAFT);
    k01.unusedUntil = 0;
    await page.evaluate((name) => window.dispatchEvent(new Event(name)), event);
    await heading(page, "Your session has ended").waitFor();
  }
});

test("nobody can go on with a session that has reached its longest time", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  await heading(page, HOME).waitFor();
  k01.ends = Date.now() + 100_000;
  await look(page);
  const note = page.getByRole("region", { name: "End of your session" });
  await note.getByText("It cannot go on for longer.").waitFor();
  assert.equal(await note.getByRole("button").count(), 0);
  await assertAccessible(page);
});

test("after the end nothing personal is left in any tab", async (t) => {
  const { k01, page } = await visitSignedIn(t, {
    path: "/messages",
    before: ({ k01 }) => {
      k01.letterbox.messages = [TASK];
    },
  });
  await page.getByText("Check the invoice of the printer").waitFor();
  const other = await page.context().newPage();
  await other.goto("/");
  await other.getByLabel("Your question").fill(DRAFT);
  k01.unusedUntil = Date.now() + 2_000;
  await look(page);
  await look(other);
  for (const each of [page, other]) {
    await heading(each, "Your session has ended").waitFor();
    assert.equal(await each.title(), "Mycelvion");
    const left = await each.content();
    assert.ok(!left.includes("invoice") && !left.includes(DRAFT), left);
    assert.equal(await each.getByRole("textbox").count(), 0);
  }
  assert.ok(!k01.called.includes("continueSession"));
  await assertAccessible(page);
  await page.getByRole("button", { name: "Sign in" }).click();
  await goOnAtIdm(page);
  await page.getByText("Check the invoice of the printer").waitFor();
  // The other tab hears of the sign-in, and nothing of before comes back with it.
  assert.equal(await other.getByLabel("Your question").inputValue(), "");
  await other.close();
});

test("whoever signs out in one tab is out in every other one", async (t) => {
  const { page } = await visitSignedIn(t);
  await heading(page, HOME).waitFor();
  const other = await page.context().newPage();
  await other.goto("/");
  await heading(other, HOME).waitFor();
  await other.getByRole("button", { name: "Sign out" }).click();
  await heading(other, "You have signed out").waitFor();
  await heading(page, "Your session has ended").waitFor();
  assert.equal(await inFocus(page), "Your session has ended");
});

test("a person who signs in after another one finds nothing of theirs", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  const field = page.getByLabel("Your question");
  await field.fill(DRAFT);
  k01.person = `p-${"1".repeat(26)}`;
  await look(page);
  await page.waitForFunction(() => document.querySelector("textarea")?.value === "");
  await heading(page, HOME).waitFor();
});

test("a question without a session ends it on the page as well", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  await page.getByLabel("Your question").fill(DRAFT);
  k01.unusedUntil = 0;
  await page.getByRole("button", { name: "Ask" }).click();
  await heading(page, "Your session has ended").waitFor();
  // The question can still be under way at K01, so the page has to end the session there.
  assert.ok(k01.called.includes("signOut"));
});

test("the number of messages is renewed in between, and says how old it is", async (t) => {
  const { k01, page } = await visitSignedIn(t, { path: "/messages" });
  await page.getByText("There are no messages for you here.").waitFor();
  const { unusedUntil } = k01;
  const reads = countOf(k01.called, "myMessages");
  k01.letterbox.messages = [TASK];
  await look(page);
  await page.getByRole("link", { name: "Messages (new: 1)" }).waitFor();
  await page.getByText("Your messages have changed meanwhile.").waitFor();
  await assertAccessible(page);
  k01.failing.set("glanceAtSession", "unavailable.provider");
  await look(page);
  const old = /^Messages \(new: 1, as of \d\d?:\d\d\s[AP]M\)$/;
  await page.getByRole("link", { name: old }).waitFor();
  assert.deepEqual([countOf(k01.called, "myMessages"), k01.unusedUntil], [reads, unusedUntil]);
  k01.failing.clear();
  await page.getByRole("button", { name: "Show them" }).click();
  await page.getByText("Check the invoice of the printer").waitFor();
  assert.equal(await page.getByText("Your messages have changed meanwhile.").count(), 0);
  await page.getByRole("link", { name: "Messages (new: 1)", exact: true }).waitFor();
  assert.equal(await inFocus(page), "Messages");
});

/** Does what the browser does when a person comes back to the tab, so the application looks. */
async function look(page: Page): Promise<void> {
  await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
}

function countOf(called: readonly string[], id: string): number {
  return called.filter((each) => each === id).length;
}
