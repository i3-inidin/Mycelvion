// What a person sees and does on the way into the application and out of it.

import assert from "node:assert/strict";
import { test } from "node:test";

import type { Page } from "playwright-core";

import { RUN } from "../stand-in/k01.ts";
import { assertAccessible } from "./accessibility.ts";
import { goOnAtIdm, visit, visitSignedIn } from "./visit.ts";

const CONVERSATION = "/conversations/019b7000-0000-7000-8000-000000000002";

test("a person signs in and comes back to the page that they wanted", async (t) => {
  const { k01, page } = await visitSignedIn(t, { path: CONVERSATION });
  await heading(page, "Mycelvion").waitFor();
  assert.equal(new URL(page.url()).pathname, CONVERSATION);
  await assertAccessible(page);
  await page.reload();
  await heading(page, "Mycelvion").waitFor();
  assert.equal(signIns(k01.called), 1);
});

test("a browser that keeps no cookies does not lead anybody in a circle", async (t) => {
  const { k01, page } = await visitSignedIn(t, {
    before: ({ k01 }) => {
      k01.hasCookies = false;
    },
  });
  await heading(page, "You are not signed in").waitFor();
  assert.equal(signIns(k01.called), 1);
  await assertAccessible(page);
  k01.hasCookies = true;
  await page.getByRole("button", { name: "Sign in" }).click();
  await goOnAtIdm(page);
  await heading(page, "Mycelvion").waitFor();
});

test("a person can sign out and in again with the keyboard alone", async (t) => {
  const { page } = await visitSignedIn(t);
  await heading(page, "Mycelvion").waitFor();
  assert.equal(await inFocus(page), "BODY");
  await page.keyboard.press("Tab");
  assert.equal(await inFocus(page), "Sign out");
  await page.keyboard.press("Enter");
  await heading(page, "You have signed out").waitFor();
  assert.equal(await inFocus(page), "You have signed out");
  await assertAccessible(page);
  await page.keyboard.press("Tab");
  assert.equal(await inFocus(page), "Sign in");
  await page.keyboard.press("Enter");
  await goOnAtIdm(page);
  await heading(page, "Mycelvion").waitFor();
});

test("whoever cannot sign out reads that they are still signed in", async (t) => {
  const { k01, page } = await visitSignedIn(t, {
    before: ({ k01 }) => {
      k01.areas = ["estonia", "latvia"];
      k01.failing.set("signOut", "unavailable.provider");
    },
  });
  await page.getByText("Area: estonia").waitFor();
  await page.getByRole("button", { name: "Sign out" }).click();
  await page.getByText("You are still signed in.").waitFor();
  assert.match(await alert(page), /This is not possible at the moment/);
  await assertAccessible(page);
  k01.failing.clear();
  await page.getByRole("button", { name: "Sign out" }).click();
  await heading(page, "You have signed out").waitFor();
});

test("an error has a text for the person and a reference for support", async (t) => {
  const { k01, page } = await visit(t, {
    before: ({ k01 }) => {
      k01.failing.set("getSession", "halted.provider");
    },
  });
  await heading(page, "That did not work").waitFor();
  assert.match(await alert(page), new RegExp(`The platform is paused.*: ${RUN}$`, "s"));
  await assertAccessible(page);
  k01.failing.clear();
  await page.getByRole("button", { name: "Try again" }).click();
  await goOnAtIdm(page);
  await heading(page, "Mycelvion").waitFor();
});

test("without an answer there is no reference, and the person can try again", async (t) => {
  const { k01, page } = await visit(t, {
    before: ({ k01 }) => {
      k01.failing.set("getSession", undefined);
    },
  });
  assert.match(await alert(page), /The platform does not answer.*try again\.$/);
  k01.failing.clear();
  await page.getByRole("button", { name: "Try again" }).click();
  await goOnAtIdm(page);
  await heading(page, "Mycelvion").waitFor();
});

test("a page that does not understand K01 any more can be loaded again", async (t) => {
  const { k01, page } = await visitSignedIn(t, {
    before: ({ k01 }) => {
      // The contract wants at least one area.
      k01.areas = [];
    },
  });
  assert.match(await alert(page), /do not fit together any more/);
  k01.areas = ["estonia"];
  await page.getByRole("button", { name: "Load the page again" }).click();
  await heading(page, "Mycelvion").waitFor();
});

test("after a fault of its own the application stops and says so", async (t) => {
  const { faults, page } = await visitSignedIn(t);
  await heading(page, "Mycelvion").waitFor();
  await page.addInitScript(() => {
    String.prototype.replaceAll = () => {
      throw new Error("a broken browser");
    };
  });
  await page.reload();
  await heading(page, "That did not work").waitFor();
  await assertAccessible(page);
  assert.match(faults.splice(0).join(), /a broken browser/);
});

test("a fault of somebody else in the page does not stop the application", async (t) => {
  const { faults, page } = await visitSignedIn(t);
  await heading(page, "Mycelvion").waitFor();
  await page.evaluate(
    () =>
      new Promise((resolve) => {
        setTimeout(() => {
          throw new Error("an extension of the browser");
        });
        setTimeout(resolve, 50);
      }),
  );
  assert.ok(await heading(page, "Mycelvion").isVisible());
  assert.match(faults.splice(0).join(), /an extension of the browser/);
});

test("a person reads their own language", async (t) => {
  const { page } = await visitSignedIn(t, { locale: "de-AT" });
  await page.getByRole("button", { name: "Abmelden" }).click();
  await heading(page, "Sie haben sich abgemeldet").waitFor();
  assert.equal(await page.locator("html").getAttribute("lang"), "de");
  await assertAccessible(page);
});

test("a page without its script says after a while that it does not start", async (t) => {
  const { page } = await visit(t, {
    before: async ({ page }) => {
      await page.route("**/*.js", (route) => route.abort());
    },
  });
  const hint = page.getByText("The application does not start.");
  assert.equal(await hint.isVisible(), false);
  await page.evaluate(() => {
    for (const each of document.getAnimations()) {
      each.finish();
    }
  });
  await hint.waitFor();
});

test("the check for accessibility finds what is wrong", async (t) => {
  const { page } = await visitSignedIn(t);
  await heading(page, "Mycelvion").waitFor();
  await page.evaluate(() => {
    document.documentElement.removeAttribute("lang");
  });
  await assert.rejects(assertAccessible(page), /html-has-lang/);
});

function heading(page: Page, name: string) {
  return page.getByRole("heading", { name, exact: true });
}

/** Waits for the message about something that did not work, and returns its text. */
async function alert(page: Page): Promise<string> {
  return page.getByRole("alert").innerText();
}

/** Returns the text of what has the focus, or the name of its element if it is a whole page. */
async function inFocus(page: Page): Promise<string> {
  return page.evaluate(() => {
    const { activeElement, body } = document;
    return activeElement === body ? "BODY" : (activeElement?.textContent ?? "");
  });
}

function signIns(called: readonly string[]): number {
  return called.filter((id) => id === "signIn").length;
}
