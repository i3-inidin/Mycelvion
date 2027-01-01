// The pages of the application and the way from one to another.

import type { Changing } from "./changing.ts";

/** The address of the page on which people ask questions. */
export const QUESTIONS = "/";

/** The address of the page with the messages of the person. */
export const MESSAGES = "/messages";

/** The address of the page with what is halted. */
export const HALTS = "/halts";

/** What the browser does for the way from one page to another. */
export interface Places {
  /** The address of the page that is open, without the name of the installation. */
  readonly open: Changing<string>;
  /** Opens another page. */
  goTo(page: string): void;
}
