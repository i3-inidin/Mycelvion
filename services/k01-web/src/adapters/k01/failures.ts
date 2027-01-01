// What a person learns when K01 refuses something, does not answer, or answers in a way that this
// application does not understand (ADR-0042).

import { Failure } from "@mycelvion/contract";
import { Catalogue } from "@mycelvion/problem";

import { Trouble, type TroubleText } from "../../domain/trouble.ts";
import errors from "./generated/k01.errors.v1.json" with { type: "json" };

const CATALOGUE = Catalogue.load("k01", errors);

/** K01 refuses the proof of this page: it belongs to a session before the last sign-in. */
const FOREIGN_PAGE = "k01.forbidden.foreign_page";

/** The texts of this application for errors about which it can say more than the catalogue. */
const OWN: ReadonlyMap<string, TroubleText> = new Map([
  [FOREIGN_PAGE, "other_session"],
  ["k01.halted.halt_state", "halts_unknown"],
  ["k01.halted.undecided", "undecided"],
  ["k01.conflict.halt_state", "halt_changed"],
  ["k01.conflict.halt_changed", "halt_changed"],
  ["k01.conflict.halt_limit", "too_many_halts"],
]);

/** K01 does not know something, or may not say that it does. */
const MISSING = "k01.invalid.not_found";

/** K01 does not end a session whose time is not over. */
const GOES_ON = "k01.conflict.goes_on";

/** Waits for a call to K01. If it has no result, the error says what the person learns. */
export async function answered<T>(call: Promise<T>): Promise<T> {
  try {
    return await call;
  } catch (thrown) {
    throw explained(thrown);
  }
}

/** Returns what a person learns if a call has failed. Every other error stays what it is. */
export function explained(thrown: unknown): unknown {
  return thrown instanceof Failure ? troubleOf(thrown) : thrown;
}

/** Returns what a person learns about a failed call. */
export function troubleOf(failure: Failure): Trouble {
  return new Trouble(textOf(failure), failure.run, failure);
}

/**
 * Tells whether K01 has kept a session that this page takes for over: it goes on, or it is one of a
 * later sign-in.
 */
export function keepsSession({ cause }: Trouble): boolean {
  const code = codeIn(cause);
  return code === GOES_ON || code === FOREIGN_PAGE;
}

/** Tells whether K01 does not know what a call was about, or may not say that it does. */
export function isMissing({ cause }: Trouble): boolean {
  return codeIn(cause) === MISSING;
}

function codeIn(cause: unknown): string | undefined {
  return cause instanceof Failure ? cause.problem?.body.code : undefined;
}

/** Returns the text for a failed call. A code that is not in the catalogue is of a newer K01. */
function textOf({ kind, problem }: Failure): TroubleText {
  if (kind === "unreachable") {
    return "no_connection";
  }
  if (problem === undefined) {
    return "reload";
  }
  const { code } = problem.body;
  return OWN.get(code) ?? CATALOGUE.entry(code)?.person_message ?? "reload";
}
