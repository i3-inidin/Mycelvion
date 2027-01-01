// What a person has to say when they end a halt (K14 LLD 3.4).

import { lengthOf } from "../conversation/question.ts";

/** The shortest and the longest justification that the contract allows, in characters. */
export const JUSTIFICATION = { shortest: 10, longest: 1000 } as const;

/** The longest observation that the contract allows, in minutes. */
export const LONGEST_OBSERVATION = 1440;

/** What a person says when they end a halt. */
export interface Consent {
  readonly justification: string;
  /** How long to observe; undefined for the time that the operator has set. */
  readonly minutes: number | undefined;
}

/** What is wrong with what a person has written. */
export interface ConsentFaults {
  readonly justification?: "too_short" | "too_long";
  readonly minutes?: "no_minutes";
}

/** Returns what a person has written as a consent, or what is wrong with it. */
export function consentOf(
  written: string,
  minutes: string,
): { readonly consent: Consent } | { readonly faults: ConsentFaults } {
  const justification = written.trim();
  const length = lengthOf(justification);
  const number = minutes.trim() === "" ? undefined : numberIn(minutes);
  const faults: ConsentFaults = {
    ...(length < JUSTIFICATION.shortest && { justification: "too_short" }),
    ...(length > JUSTIFICATION.longest && { justification: "too_long" }),
    ...(number === null && { minutes: "no_minutes" }),
  };
  if (number === null || Object.keys(faults).length > 0) {
    return { faults };
  }
  return { consent: { justification, minutes: number } };
}

/** Returns the minutes that somebody has written, or null if they are none that can be. */
function numberIn(text: string): number | null {
  const number = /^\d{1,4}$/.test(text.trim()) ? Number(text) : 0;
  return number >= 1 && number <= LONGEST_OBSERVATION ? number : null;
}
