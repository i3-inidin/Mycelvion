// What everybody sees when something is halted, also without a role for halts.

import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";

import type { Page } from "playwright-core";

import type { K01 } from "../stand-in/k01.ts";
import { assertAccessible } from "./accessibility.ts";
import { alert } from "./sight.ts";
import { type Visit, visitSignedIn, type Wishes } from "./visit.ts";

const SINCE = "2026-12-30T12:00:00.000Z";

test("whoever comes in reads that everything is halted, and that no area helps", async (t) => {
  const { page } = await visitInTwo(t, (k01) => {
    k01.brake.standstills = [{ scope: "installation", effect: "stop", since: SINCE }];
    k01.failing.set("startConversation", "halted.halt");
  });
  await page.getByText("Everything is halted. Only halts can be ordered and ended.").waitFor();
  await page.getByText(/Since Dec 30, 2026/).waitFor();
  await assertAccessible(page);
  await ask(page);
  assert.match(await alert(page), /The platform is paused/);
  assert.equal(await page.getByText("If only the area").count(), 0);
});

test("a person sees which area is halted, and still gets into it", async (t) => {
  const { page } = await visitInTwo(t, (k01) => {
    k01.brake.standstills = [{ scope: "area", area: "latvia", effect: "stop", since: SINCE }];
  });
  await page.getByText("The area latvia is halted.").waitFor();
  await page.getByRole("button", { name: "Change the area" }).click();
  await page.getByRole("button", { name: "Go to latvia, which is halted" }).click();
  await page.getByText("Area: latvia").waitFor();
});

test("a question that fails because of a halt shows at once how far it reaches", async (t) => {
  const { k01, page } = await visitInTwo(t, () => undefined);
  k01.brake.standstills = [{ scope: "area", area: "estonia", effect: "stop", since: SINCE }];
  k01.failing.set("startConversation", "halted.halt");
  await ask(page);
  await page.getByText("The area estonia is halted.").waitFor();
  await page.getByText("If only the area estonia is paused").waitFor();
});

test("halted actions and a state that nobody knows have their own words", async (t) => {
  const prepare = (k01: K01) => {
    k01.brake.standstills = [
      { scope: "unknown", effect: "stop" },
      { scope: "area", area: "estonia", effect: "read_only", since: SINCE },
    ];
  };
  const { page } = await visitInTwo(t, prepare, { locale: "de-DE" });
  await page.getByText("Im Moment kann niemand sagen, was angehalten ist").waitFor();
  await page.getByText("Alle Aktionen im Bereich estonia sind angehalten.").waitFor();
  await assertAccessible(page);
});

/** Opens the application for somebody with two areas. */
function visitInTwo(
  t: TestContext,
  prepare: (k01: K01) => void,
  wishes: Wishes = {},
): Promise<Visit> {
  return visitSignedIn(t, {
    ...wishes,
    before: ({ k01 }) => {
      k01.areas = ["estonia", "latvia"];
      prepare(k01);
    },
  });
}

async function ask(page: Page): Promise<void> {
  await page.getByLabel("Your question").fill("When does the contract end?");
  await page.getByRole("button", { name: "Ask" }).click();
}
