// What a person sees and does on the way into the application and out of it.

import assert from "node:assert/strict";
import { test } from "node:test";

import { RUN } from "../stand-in/k01.ts";
import { assertAccessible } from "./accessibility.ts";
import { alert, heading, HOME, inFocus } from "./sight.ts";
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
  await heading(page, HOME).waitFor();
});

test("a link in a portal leads to the IDM that it names, and later back to it", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  await page.getByRole("button", { name: "Sign out" }).click();
  await heading(page, "You have signed out").waitFor();
  await page.goto(`${k01.elsewhere}/portal?connection=partnres`);
  await page.getByRole("link", { name: "Mycelvion" }).click();
  await page.getByText("This address is wrong.").waitFor();
  await page.goto(`${k01.elsewhere}/portal?connection=partners`);
  await page.getByRole("link", { name: "Mycelvion" }).click();
  // The first sign-in has led nowhere, so the application does not begin another one by itself.
  await heading(page, "You are not signed in").waitFor();
  assert.equal(page.url(), `${k01.address}/`);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await page.getByText("IDM: partners").waitFor();
  await goOnAtIdm(page);
  await heading(page, HOME).waitFor();
  await page.getByRole("button", { name: "Sign out" }).click();
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.getByText("IDM: partners").waitFor();
});

test("a wrong link is forgotten as soon as somebody signs in", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  await page.getByRole("button", { name: "Sign out" }).click();
  await heading(page, "You have signed out").waitFor();
  await page.goto(`${k01.elsewhere}/portal?connection=partnres`);
  await page.getByRole("link", { name: "Mycelvion" }).click();
  await page.getByRole("link", { name: "to the sign-in" }).click();
  await page.getByText("IDM: the first one").waitFor();
  await goOnAtIdm(page);
  await heading(page, HOME).waitFor();
  await page.getByRole("button", { name: "Sign out" }).click();
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.getByText("IDM: the first one").waitFor();
});

test("whoever does not belong to the IDM of a link signs in another way", async (t) => {
  const { k01, page } = await visit(t);
  // Until it is there, the application is still on its way and would lead away from the portal.
  await page.getByText("IDM: the first one").waitFor();
  await page.goto(`${k01.elsewhere}/portal?connection=partners`);
  await page.getByRole("link", { name: "Mycelvion" }).click();
  await page.getByText("A link has chosen over which organisation you sign in.").waitFor();
  await assertAccessible(page);
  await page.getByRole("button", { name: "Sign in another way" }).click();
  await page.getByText("IDM: the first one").waitFor();
  await goOnAtIdm(page);
  await heading(page, HOME).waitFor();
});

test("people can sign in when the storage of the browser takes nothing", async (t) => {
  const { page } = await visit(t, {
    before: async ({ page }) => {
      await page.addInitScript(() => {
        Storage.prototype.setItem = () => {
          throw new DOMException("full", "QuotaExceededError");
        };
      });
    },
  });
  await heading(page, "You are not signed in").waitFor();
  await page.getByRole("button", { name: "Sign in" }).click();
  await goOnAtIdm(page);
  await heading(page, HOME).waitFor();
});

test("a link on a page changes nothing for somebody who is signed in", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  await heading(page, HOME).waitFor();
  await page.goto(`${k01.elsewhere}/portal?connection=partners`);
  await page.getByRole("link", { name: "Mycelvion" }).click();
  await heading(page, HOME).waitFor();
  assert.equal(page.url(), `${k01.address}/`);
  assert.equal(signIns(k01.called), 2);
  await page.getByRole("button", { name: "Sign out" }).click();
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.getByText("IDM: the first one").waitFor();
});

test("a person can sign out and in again with the keyboard alone", async (t) => {
  const { page } = await visitSignedIn(t);
  await heading(page, HOME).waitFor();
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
  await heading(page, HOME).waitFor();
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

test("whoever signs out without an answer does not read that they are still in", async (t) => {
  const { k01, page } = await visitSignedIn(t);
  // Chrome sends a request once more by itself if a connection that it has used before ends without
  // an answer. So every answer has to be lost: the second one would say that the session is over.
  k01.losing.add("signOut");
  k01.failing.set("glanceAtSession", "unavailable.provider");
  await page.getByRole("button", { name: "Sign out" }).click();
  await page.getByText("It is not known yet whether you are signed out.").waitFor();
  assert.match(await alert(page), /The platform does not answer/);
  assert.equal(await page.getByText("You are still signed in.").count(), 0);
  await assertAccessible(page);
  k01.losing.clear();
  k01.failing.clear();
  await page.evaluate(() => window.dispatchEvent(new Event("online")));
  await heading(page, "Your session has ended").waitFor();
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
  await heading(page, HOME).waitFor();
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
  await heading(page, HOME).waitFor();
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
  await heading(page, HOME).waitFor();
});

test("after a fault of its own the application stops and says so", async (t) => {
  const { faults, page } = await visitSignedIn(t);
  await heading(page, HOME).waitFor();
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
  await heading(page, HOME).waitFor();
  await page.evaluate(
    () =>
      new Promise((resolve) => {
        setTimeout(() => {
          throw new Error("an extension of the browser");
        });
        setTimeout(resolve, 50);
      }),
  );
  assert.ok(await heading(page, HOME).isVisible());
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
  await heading(page, HOME).waitFor();
  await page.evaluate(() => {
    document.documentElement.removeAttribute("lang");
  });
  await assert.rejects(assertAccessible(page), /html-has-lang/);
});

function signIns(called: readonly string[]): number {
  return called.filter((id) => id === "signIn").length;
}
