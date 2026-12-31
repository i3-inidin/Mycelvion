// What K01 says about halts to a person, and what the application knows about them.

import type { Trouble } from "../trouble.ts";
import type { Halt, Rights } from "./halt.ts";

/** A part of the halts, the newest first. */
export interface Page {
  readonly halts: readonly Halt[];
  /** Whether there are no older ones. */
  readonly isLast: boolean;
}

/** What K01 does for this part. Whatever does not work is a Trouble. */
export interface Halts {
  /** Returns what the person may do. */
  rights(): Promise<Rights>;
  /**
   * Returns the newest halts that the person may see, or those that follow one of them. If that one
   * is gone, there is no page.
   */
  list(before?: string): Promise<Page | undefined>;
}

/** What the application has found. */
export interface Found {
  /** The newest first. */
  readonly halts: readonly Halt[];
  /** When it asked. */
  readonly asOf: Date;
  /** Whether these are all. */
  readonly isComplete: boolean;
}

/**
 * What there is to show. Halts that were not found are something else than none: whoever may see
 * none gets a trouble, and so does everybody when nobody knows what is halted.
 */
export interface BookState {
  /** Undefined as long as nothing was found. */
  readonly found: Found | undefined;
  /** Undefined as long as K01 has not said them. */
  readonly rights: Rights | undefined;
  /** Whether the application is looking for the halts at the moment. */
  readonly isLooking: boolean;
  /** The IDs of halts to whose end somebody had agreed, but no second person in time. */
  readonly lapsed: readonly string[];
  /** Why the last look has not found everything, so that what was found is not how it is now. */
  readonly missed: Trouble | undefined;
}
