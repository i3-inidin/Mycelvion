// What K01 does with halts for a person, and what the application knows about them.

import type { Trouble } from "../trouble.ts";
import type { Halt, Rights } from "./halt.ts";
import type { Consent } from "./release.ts";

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
  /** Returns one halt as it is now. */
  read(halt: string): Promise<Halt>;
  /** Confirms a halt of the installation as the second person. */
  confirm(halt: string): Promise<Halt>;
  /** Agrees that a halt ends. */
  release(halt: string, consent: Consent): Promise<Halt>;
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

/** What a person does with a halt. */
export interface Act {
  readonly kind: "confirm" | "release";
  /** The ID of the halt. */
  readonly halt: string;
}

/** What has not worked. */
export interface Failure {
  readonly act: Act;
  readonly trouble: Trouble;
  /** Whether the halt can be another one now than the page shows, and it may have happened. */
  readonly isUncertain: boolean;
}

/** What has worked, with the halt after it. */
export interface Success {
  readonly act: Act;
  readonly halt: Halt;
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
  /** What the person has just wanted and is not done yet. */
  readonly open: Act | undefined;
  readonly failure: Failure | undefined;
  readonly success: Success | undefined;
}
