// What a person learns when something did not work. The exact cause stays in the logs; the
// reference leads whoever helps to everything about it.

import type { PersonMessage } from "@mycelvion/problem";

/**
 * Names the text that the person reads. The platform names one for every error it has (ADR-0042).
 * The others belong to this application: no_connection when no answer came, other_session when
 * somebody has signed in anew since this page was opened, and reload when this page and the
 * platform do not understand each other. Four are about halts, where people have to know more
 * exactly what holds: nobody knows what is halted, nobody can decide who may do what, the halt is
 * in another state, and there are too many of them. With other_area the page shows another area
 * than the one in which the person is by now.
 */
export type TroubleText =
  | PersonMessage
  | "no_connection"
  | "other_session"
  | "other_area"
  | "reload"
  | "halts_unknown"
  | "undecided"
  | "halt_changed"
  | "too_many_halts";

/** Something that a person wanted did not work. */
export class Trouble extends Error {
  override readonly name = "Trouble";
  /** The text that the person reads. */
  readonly text: TroubleText;
  /** The run in which it happened; undefined if no answer came from the platform. */
  readonly reference: string | undefined;

  constructor(text: TroubleText, reference: string | undefined, cause: Error) {
    super(cause.message, { cause });
    this.text = text;
    this.reference = reference;
  }

  /**
   * Whether nobody knows what the platform has done: no answer came, or none that this page
   * understands. It may have done what the person wanted.
   */
  get leavesOpen(): boolean {
    return this.text === "no_connection" || this.text === "reload";
  }
}

/** Returns the trouble that was thrown. Everything else is a fault of the program and goes on. */
export function troubleIn(thrown: unknown): Trouble {
  if (thrown instanceof Trouble) {
    return thrown;
  }
  throw thrown;
}
