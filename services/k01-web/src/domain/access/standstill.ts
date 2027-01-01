// What stands still for a person, so that they can see how far it reaches (K01 LLD part 4, 3.3).

import type { Effect } from "../halts/halt.ts";

/** Milliseconds by which the same time can differ between two answers of K01. */
const MARGIN = 60_000;

/** Something that stands still. Who has halted it and why, only the page with the halts says. */
export interface Standstill {
  /** Everything, one area of the person, or nobody knows what, so that it is everything. */
  readonly scope: "installation" | "area" | "unknown";
  /** Only with the scope area. It need not be the one in which the person works. */
  readonly area: string | undefined;
  readonly effect: Effect;
  /** Undefined if nobody knows it. */
  readonly since: Date | undefined;
}

/** Tells whether everything stands still, so that no other area helps. */
export function isEverywhere(standstills: readonly Standstill[]): boolean {
  return standstills.some(({ scope, effect }) => scope !== "area" && effect === "stop");
}

/** Tells whether everything in one area stands still. */
export function isHalted(standstills: readonly Standstill[], area: string): boolean {
  return standstills.some((each) => each.area === area && each.effect === "stop");
}

/** Tells whether two answers of K01 say the same, whatever their way here has taken. */
export function isSame(some: readonly Standstill[], others: readonly Standstill[]): boolean {
  return (
    some.length === others.length &&
    some.every((one, index) => {
      const other = others[index];
      return (
        one.scope === other?.scope &&
        one.area === other.area &&
        one.effect === other.effect &&
        Math.abs((one.since?.getTime() ?? 0) - (other.since?.getTime() ?? 0)) < MARGIN
      );
    })
  );
}
