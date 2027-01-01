// How a person halts something, and what they learn about it.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";

import type { Page } from "playwright-core";

import { haltWith, inTime } from "../stand-in/brake.ts";
import type { K01 } from "../stand-in/k01.ts";
import { assertAccessible } from "./accessibility.ts";
import { alert, focusOn, heading } from "./sight.ts";
import { type Visit, visitSignedIn } from "./visit.ts";

const ALL = "Your order: The whole installation";
const TOOL = "Your order: The tool erp-payments";

test("a person halts a tool with the keyboard, and everything there stops", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.brake.scopes = { decided: true, order: ["agent", "tool"], release: [] };
  });
  await page.getByRole("button", { name: "Halt something" }).press("Enter");
  assert.ok(await page.getByLabel("Everything").isChecked());
  await page.getByRole("button", { name: "Halt this now" }).press("Enter");
  assert.equal(await page.getByRole("alert").count(), 2);
  assert.ok(await isFocused(page, "What should stop?"));
  await assertAccessible(page);
  await page.getByLabel("What should stop?").selectOption("a tool");
  await page.getByLabel("Which one exactly?").fill("erp-payments@2");
  await page.getByLabel("Why?").selectOption("misuse");
  await page.getByLabel("Which one exactly?").press("Enter");
  assert.match(await alert(page), /This is no name of a tool/);
  await page.getByLabel("Which one exactly?").fill("erp-payments");
  await page.getByText("This stops everything here: The tool erp-payments.").waitFor();
  await page.getByLabel("Which one exactly?").press("Enter");
  await page.getByText("The halt is in force since").waitFor();
  await focusOn(page, TOOL);
  await page.getByText("The platform knows what you have halted.").waitFor();
  await heading(page, "The tool erp-payments").waitFor();
  assert.deepEqual(k01.brake.halts[0]?.reason, { code: "misuse" });
  await assertAccessible(page);
  await page.getByRole("button", { name: "Halt something else" }).press("Enter");
  await focusOn(page, "Halt something");
  assert.equal(await page.getByLabel("What should stop?").inputValue(), "");
});

test("a halt of something that nobody knows says that it may stop nothing", async (t) => {
  const { page } = await open(t, (k01) => {
    k01.brake.check = "not_found";
  });
  await halt(page, "an agent", `a-${"3".repeat(26)}`);
  await page.getByText("If the name is wrong, the halt stops nothing.").waitFor();
});

test("a halt of the installation stops nothing before a second person confirms it", async (t) => {
  const { page } = await open(t, () => undefined);
  await choose(page, "the whole installation");
  await page.getByText("It stops nothing until a second person confirms it").waitFor();
  await page.getByRole("button", { name: "Halt this now" }).click();
  await heading(page, ALL).waitFor();
  await page.getByText("The halt stops nothing yet.").waitFor();
  assert.equal(await page.getByRole("button", { name: "Confirm this halt" }).count(), 0);
});

test("with a documented review the installation stops at once", async (t) => {
  const { page } = await open(t, () => undefined);
  await choose(page, "the whole installation");
  await page.getByLabel("Documented review (optional)").fill("R/2026-7");
  await page.getByRole("button", { name: "Halt this now" }).click();
  await page.getByText("The halt is in force since").waitFor();
});

test("two people who order the same at the same moment do not wait for each other", async (t) => {
  const { page } = await open(t, (k01) => {
    const waits = { state: "pending", confirm_until: inTime(60_000) } as const;
    k01.brake.halts = [haltWith(1, { scope: "installation", ...waits })];
  });
  await choose(page, "the whole installation");
  await page.getByText("already waiting for a second person, further down").waitFor();
  await assertAccessible(page);
  await page.getByRole("button", { name: "Halt this now" }).click();
  await page.getByText("your order has confirmed theirs").waitFor();
});

test("an order whose answer was lost goes out again and halts nothing twice", async (t) => {
  const { k01, page } = await open(t, () => undefined);
  k01.failing.set("orderHalt", "halted.halt_state");
  await halt(page, "an agent", `a-${"3".repeat(26)}`);
  await page.getByText("It is not certain whether the halt is in force.").waitFor();
  k01.failing.clear();
  k01.brake.losesAnswers = true;
  await page.getByRole("button", { name: "Halt this now" }).click();
  await page.getByText("It is not certain whether the halt is in force.").waitFor();
  k01.brake.losesAnswers = false;
  await page.getByRole("button", { name: "Halt this now" }).click();
  await page.getByText("The halt is in force since").waitFor();
  assert.equal(k01.brake.halts.length, 1);
});

test("a name that the platform refuses says so, and the form stays as it is", async (t) => {
  const { k01, page } = await open(t, () => undefined);
  k01.failing.set("orderHalt", "invalid.request");
  await halt(page, "an agent", `a-${"3".repeat(26)}`);
  await page.getByText("it cannot be the name of such a thing").waitFor();
  await page.getByText("Nothing has been halted by this.").waitFor();
  assert.equal(await page.getByLabel("Which one exactly?").inputValue(), `a-${"3".repeat(26)}`);
  await assertAccessible(page);
});

test("an order can be given when nobody can say who may do what or what is halted", async (t) => {
  const { page } = await open(t, (k01) => {
    k01.failing.set("listHaltScopes", "halted.halt_state");
    k01.failing.set("listHalts", "halted.halt_state");
  });
  await choose(page, "the area estonia");
  await page.getByRole("button", { name: "Halt this now" }).click();
  await page.getByText("The halt is in force since").waitFor();
});

test("an old page can go back to its area and halts it then", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.areas = ["estonia", "latvia"];
  });
  await choose(page, "the area estonia");
  // Another browser window with the same session, of which this page does not hear.
  k01.area = "latvia";
  await page.getByRole("button", { name: "Halt this now" }).click();
  assert.match(await alert(page), /You are not in the area any more that this page shows/);
  await page.getByText("You are in the area latvia now").waitFor();
  await page.getByText("This page still shows the area estonia.").waitFor();
  await page.getByText("Nothing has been halted by this.").waitFor();
  assert.equal(await page.getByText("You are not allowed").count(), 0);
  await assertAccessible(page);
  await page.getByRole("button", { name: "Go back to estonia" }).press("Enter");
  await page.getByText("You are in the area estonia again.").waitFor();
  assert.equal(await page.getByRole("alert").count(), 0);
  assert.deepEqual([k01.area, k01.brake.halts.length], ["estonia", 0]);
  assert.equal(await page.getByLabel("Why?").inputValue(), "incident");
  await page.getByRole("button", { name: "Halt this now" }).click();
  await page.getByText("The halt is in force since").waitFor();
  assert.equal(k01.brake.halts[0]?.target, "estonia");
});

test("after the way back a halt does not speak of another area any more", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.areas = ["estonia", "latvia"];
    k01.brake.halts = [
      haltWith(1, { scope: "installation", state: "pending", confirm_until: inTime(60_000) }),
    ];
  });
  const button = page.getByRole("button", { name: "Confirm this halt" });
  await button.waitFor();
  k01.area = "latvia";
  k01.failing.set("confirmHalt", "forbidden.denied");
  await button.click();
  assert.match(await alert(page), /You are not in the area any more that this page shows/);
  await page.getByRole("button", { name: "Go back to estonia" }).click();
  await page.getByText("You are in the area estonia again.").waitFor();
  assert.equal(await page.getByRole("alert").count(), 0);
});

test("whoever goes on in the other area gets the page of that one", async (t) => {
  const { k01, page } = await open(t, (k01) => {
    k01.areas = ["estonia", "latvia"];
  });
  await choose(page, "the area estonia");
  k01.area = "latvia";
  await page.getByRole("button", { name: "Halt this now" }).click();
  await page.getByRole("button", { name: "Go on in latvia" }).click();
  await page.getByText("Area: latvia").waitFor();
  await choose(page, "the area latvia");
  assert.equal(await page.getByRole("alert").count(), 0);
});

test("whoever may not halt anything is not asked for it", async (t) => {
  const { page } = await open(t, (k01) => {
    k01.brake.scopes = { decided: true, order: [], release: ["agent"] };
  });
  await page.getByText(/^As of /).waitFor();
  assert.equal(await page.getByRole("button", { name: "Halt something" }).count(), 0);
});

/** Opens the page with the halts. */
function open(t: TestContext, prepare: (k01: K01) => void): Promise<Visit> {
  return visitSignedIn(t, {
    path: "/halts",
    before: ({ k01 }) => {
      prepare(k01);
    },
  });
}

/** Opens the form and chooses what to halt, because of an incident. */
async function choose(page: Page, scope: string): Promise<void> {
  await page.getByRole("button", { name: "Halt something" }).click();
  await page.getByLabel("What should stop?").selectOption(scope);
  await page.getByLabel("Why?").selectOption("incident");
}

/** Halts one thing. */
async function halt(page: Page, scope: string, target: string): Promise<void> {
  await choose(page, scope);
  await page.getByLabel("Which one exactly?").fill(target);
  await page.getByRole("button", { name: "Halt this now" }).click();
}

async function isFocused(page: Page, label: string): Promise<boolean> {
  return page.getByLabel(label).evaluate((control) => control === document.activeElement);
}
