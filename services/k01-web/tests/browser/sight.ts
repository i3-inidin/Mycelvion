// What a person finds on a page, by what they see and not by how the page is built.

import type { Locator, Page } from "playwright-core";

/** The heading for somebody who is signed in. */
export const HOME = "Ask the knowledge of your organisation";

/** Returns a heading. */
export function heading(page: Page, name: string): Locator {
  return page.getByRole("heading", { name, exact: true });
}

/** Waits for the message about something that did not work, and returns its text. */
export async function alert(page: Page): Promise<string> {
  return page.getByRole("alert").innerText();
}

/** Returns the text of what has the focus, or the name of its element if it is a whole page. */
export async function inFocus(page: Page): Promise<string> {
  return page.evaluate(() => {
    const { activeElement, body } = document;
    return activeElement === body ? "BODY" : (activeElement?.textContent ?? "");
  });
}
