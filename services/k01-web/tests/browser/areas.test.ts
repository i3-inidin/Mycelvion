// What somebody with several areas sees, and how they go from one to another.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";

import type { K01 } from "../stand-in/k01.ts";
import { assertAccessible } from "./accessibility.ts";
import { alert, heading, HOME, inFocus } from "./sight.ts";
import { type Visit, visitSignedIn } from "./visit.ts";

const DRAFT = "When does the contract with";
const CHOICE = "Go on in another area";

test("a person goes on in another area, and nothing of the one before comes along", async (t) => {
  const { k01, page } = await visitInTwo(t);
  await page.getByLabel("Your question").fill(DRAFT);
  const other = await page.context().newPage();
  await other.goto("/");
  await other.getByLabel("Your question").fill(DRAFT);
  const change = page.getByRole("button", { name: "Change the area" });
  await change.press("Enter");
  await heading(page, CHOICE).waitFor();
  assert.equal(await inFocus(page), CHOICE);
  await page.getByText("also what you have written and not sent").waitFor();
  assert.equal(await change.getAttribute("aria-expanded"), "true");
  await assertAccessible(page);
  await page.keyboard.press("Tab");
  assert.equal(await inFocus(page), "Go to latvia");
  k01.slow.set("chooseArea", 2_000);
  await page.keyboard.press("Enter");
  await page.getByText("The platform is changing to the area latvia.").waitFor();
  for (const each of [page, other]) {
    await each.getByText("Area: latvia").waitFor();
    assert.equal(await each.getByLabel("Your question").inputValue(), "");
    assert.equal(await heading(each, CHOICE).count(), 0);
  }
  assert.equal(await inFocus(page), HOME);
  await other.close();
});

test("whoever decides against another area stays where they are", async (t) => {
  const { k01, page } = await visitInTwo(t);
  await page.getByLabel("Your question").fill(DRAFT);
  const change = page.getByRole("button", { name: "Change the area" });
  await change.click();
  await change.click();
  await heading(page, CHOICE).waitFor({ state: "detached" });
  assert.equal(await page.getByLabel("Your question").inputValue(), DRAFT);
  assert.ok(!k01.called.includes("chooseArea"));
});

test("a person whose area is paused finds the way to another one", async (t) => {
  const { k01, page } = await visitInTwo(t);
  k01.failing.set("startConversation", "halted.halt");
  await page.getByLabel("Your question").fill(DRAFT);
  await page.getByRole("button", { name: "Ask" }).click();
  await page.getByText("If only the area estonia is paused").waitFor();
  await assertAccessible(page);
  await page.getByRole("main").getByRole("button", { name: "Change the area" }).click();
  assert.equal(await inFocus(page), CHOICE);
  k01.failing.clear();
  await page.getByRole("button", { name: "Go to latvia" }).click();
  await page.getByText("Area: latvia").waitFor();
});

test("whoever cannot go to another area reads that they are still in the one before", async (t) => {
  const { k01, page } = await visitInTwo(t);
  k01.failing.set("chooseArea", "halted.halt");
  await page.getByLabel("Your question").fill(DRAFT);
  await page.getByRole("button", { name: "Change the area" }).click();
  await page.getByRole("button", { name: "Go to latvia" }).click();
  assert.match(await alert(page), /The platform is paused/);
  await page.getByText("You are still in the area estonia, not in latvia.").waitFor();
  // Somebody who is at the choice already needs no way to it.
  assert.equal(await page.getByText("If only the area").count(), 0);
  assert.equal(await page.getByLabel("Your question").inputValue(), DRAFT);
  await assertAccessible(page);
});

test("a person learns of another area also when the answer of K01 is lost", async (t) => {
  const { k01, page } = await visitInTwo(t);
  await page.getByLabel("Your question").fill(DRAFT);
  k01.losing.add("chooseArea");
  k01.failing.set("glanceAtSession", "unavailable.provider");
  await page.getByRole("button", { name: "Change the area" }).click();
  await page.getByRole("button", { name: "Go to latvia" }).click();
  assert.match(await alert(page), /The platform does not answer/);
  await page.getByText("whether you are in the area estonia or in latvia").waitFor();
  assert.equal(await page.getByText("You are still in the area").count(), 0);
  await assertAccessible(page);
  k01.failing.clear();
  await page.evaluate(() => window.dispatchEvent(new Event("online")));
  await page.getByText("Area: latvia").waitFor();
  assert.equal(await page.getByLabel("Your question").inputValue(), "");
  assert.equal(await heading(page, CHOICE).count(), 0);
});

test("a question waits until it is known in which area it would end up", async (t) => {
  const { k01, page } = await visitInTwo(t);
  k01.failing.set("chooseArea", undefined);
  k01.failing.set("glanceAtSession", "unavailable.provider");
  await page.getByRole("button", { name: "Change the area" }).click();
  await page.getByRole("button", { name: "Go to latvia" }).click();
  await page.getByText("whether you are in the area estonia or in latvia").waitFor();
  const field = page.getByLabel("Your question");
  await field.fill(DRAFT);
  await page.getByRole("button", { name: "Ask" }).click();
  await page.getByText("Your question is not sent yet.").waitFor();
  await assertAccessible(page);
  await page.getByRole("button", { name: "Stop" }).click();
  await page.getByText("You have stopped the question.").waitFor();
  assert.equal(await field.inputValue(), DRAFT);
  await page.getByRole("button", { name: "Ask" }).click();
  await page.getByText("Your question is not sent yet.").waitFor();
  assert.ok(!k01.called.includes("startConversation") && !k01.called.includes("ask"));
  k01.failing.clear();
  await page.evaluate(() => window.dispatchEvent(new Event("online")));
  const asked = await k01.desk.next();
  assert.equal(asked.question, DRAFT);
  await page.getByText("Your question is on its way.").waitFor();
});

test("a question for the area before gets into no other one", async (t) => {
  const { k01, page } = await visitInTwo(t);
  await page.getByLabel("Your question").fill(DRAFT);
  // Somebody has changed the area in another tab, and this one has not heard of it.
  k01.area = "latvia";
  await page.getByRole("button", { name: "Ask" }).click();
  await page.getByText("Area: latvia").waitFor();
  assert.equal(await page.getByLabel("Your question").inputValue(), "");
  assert.ok(k01.called.includes("startConversation") && !k01.called.includes("ask"));
});

test("without an answer and without a change a person learns that they stay", async (t) => {
  const { k01, page } = await visitInTwo(t);
  k01.failing.set("chooseArea", undefined);
  await page.getByLabel("Your question").fill(DRAFT);
  await page.getByRole("button", { name: "Change the area" }).click();
  await page.getByRole("button", { name: "Go to latvia" }).click();
  await page.getByText("You are still in the area estonia, not in latvia.").waitFor();
  assert.match(await alert(page), /The platform does not answer/);
  assert.equal(await page.getByLabel("Your question").inputValue(), DRAFT);
});

test("a person who does not belong to the chosen area any more is signed out", async (t) => {
  const { k01, page } = await visitInTwo(t);
  await page.getByRole("button", { name: "Change the area" }).click();
  k01.refusesAreas = true;
  await page.getByRole("button", { name: "Go to latvia" }).click();
  await heading(page, "Your session has ended").waitFor();
});

test("messages of another area lead to the choice", async (t) => {
  const { page } = await visitInTwo(t, "/messages", (k01) => {
    k01.letterbox.elsewhere = [{ area: "latvia", unseen: 2 }];
  });
  await page.getByText("latvia: 2").waitFor();
  await page.getByRole("main").getByRole("button", { name: "Change the area" }).click();
  await heading(page, CHOICE).waitFor();
  assert.equal(await inFocus(page), CHOICE);
});

test("whoever has one area is not asked for another one", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  k01.failing.set("startConversation", "halted.halt");
  await page.getByLabel("Your question").fill(DRAFT);
  await page.getByRole("button", { name: "Ask" }).click();
  assert.match(await alert(page), /The platform is paused/);
  assert.equal(await page.getByRole("button", { name: "Change the area" }).count(), 0);
});

/** Opens a page of the application for somebody with two areas. */
async function visitInTwo(
  t: TestContext,
  path = "/",
  prepare: (k01: K01) => void = () => undefined,
): Promise<Visit> {
  const visit = await visitSignedIn(t, {
    path,
    before: ({ k01 }) => {
      k01.areas = ["estonia", "latvia"];
      prepare(k01);
    },
  });
  await visit.page.getByText("Area: estonia").waitFor();
  return visit;
}
