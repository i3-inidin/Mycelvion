// What a person has to say when they halt something (K14 LLD 2 and 3.2).

import { lengthOf } from "../conversation/question.ts";
import type { Effect, Scope } from "./halt.ts";

/** Why people halt something. */
export const REASONS = ["incident", "misuse", "test", "report", "other"] as const;

/** One of the reasons. */
export type OrderReason = (typeof REASONS)[number];

/** All that people can halt, for the case that nobody says what this person may halt. */
export const SCOPES: readonly Scope[] = [
  "installation",
  "area",
  "agent",
  "tool",
  "action_type",
  "task",
  "token",
  "key",
];

/** The longest text for a reason that the contract allows, in characters. */
export const LONGEST_REASON = 500;

const LONGEST_TARGET = 240;
const LONGEST_REVIEW = 256;

const ID = "[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}";
/** The form of every ID in the registry, also of one that is no version 7. */
const ENTRY = "[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}";

/**
 * The form of what exactly to halt. K14 takes a name only if it has the form of its scope. It
 * cannot tell whether something with this name exists, and a halt of the wrong name stops nothing.
 * So the ID of an entry in the registry is no name of a tool, and neither is a name with a version.
 */
const FORMS: Readonly<Record<Exclude<Scope, "installation" | "area">, RegExp>> = {
  agent: /^a-[0-9a-z]{26}$/,
  tool: new RegExp(`^(?!${ENTRY}$)[a-z0-9][a-z0-9-]{1,62}$`),
  action_type: /^[a-z][a-z0-9-]{1,15}\.[a-z][a-z0-9-]{1,31}$/,
  task: new RegExp(`^${ID}$`),
  token: new RegExp(`^${ID}$`),
  key: /^[a-z0-9][a-z0-9.-]*\/[a-z0-9][a-z0-9._-]*@[0-9]+$/,
};
const REVIEW = /^[A-Za-z0-9][A-Za-z0-9._:/#+~=%-]*(@[0-9]+)?$/;

/** What a person has entered so far. */
export interface Draft {
  readonly scope: Scope | undefined;
  readonly target: string;
  readonly effect: Effect;
  readonly reason: OrderReason | undefined;
  readonly text: string;
  readonly review: string;
}

/** What a person orders. */
export interface Order {
  readonly scope: Scope;
  /** Undefined for the installation. */
  readonly target: string | undefined;
  readonly effect: Effect;
  readonly reason: OrderReason;
  readonly text: string | undefined;
  /** The documented review that stands in for a second person; only for the installation. */
  readonly review: string | undefined;
}

/** What is wrong with a draft. */
export interface DraftFaults {
  readonly scope?: "missing";
  readonly target?: "wrong_form";
  readonly reason?: "missing";
  readonly text?: "too_long";
  readonly review?: "wrong_form";
}

/**
 * Returns what a person has entered as an order, or what is wrong with it. The area is the one in
 * which they work: they can halt no other one.
 */
export function orderFrom(
  draft: Draft,
  area: string,
): { readonly order: Order } | { readonly faults: DraftFaults } {
  const { scope, effect, reason } = draft;
  const target = targetOf(draft, area);
  const text = draft.text.trim();
  const review = scope === "installation" ? draft.review.trim() : "";
  const isTooLong = lengthOf(text) > LONGEST_REASON;
  const isReview = review === "" || (REVIEW.test(review) && review.length <= LONGEST_REVIEW);
  if (scope === undefined || target === null || reason === undefined || isTooLong || !isReview) {
    return {
      faults: {
        ...(scope === undefined && { scope: "missing" }),
        ...(target === null && { target: "wrong_form" }),
        ...(reason === undefined && { reason: "missing" }),
        ...(isTooLong && { text: "too_long" }),
        ...(!isReview && { review: "wrong_form" }),
      },
    };
  }
  const order = { scope, target, effect, reason };
  return { order: { ...order, text: written(text), review: written(review) } };
}

/** Returns what exactly a draft names, or null if that cannot be the name of such a thing. */
function targetOf({ scope, target }: Draft, area: string): string | null | undefined {
  if (scope === undefined || scope === "installation") {
    return undefined;
  }
  if (scope === "area") {
    return area;
  }
  const name = target.trim();
  return FORMS[scope].test(name) && name.length <= LONGEST_TARGET ? name : null;
}

function written(text: string): string | undefined {
  return text === "" ? undefined : text;
}
