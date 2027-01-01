// How long this application waits for K01. K01 gives up earlier, so its own error comes first.

/** Milliseconds until an answer is complete, or until a stream begins; K01 begins it at once. */
export const LONGEST_WAIT = 30_000;

/** Milliseconds for which a stream may be silent. K01 gives a sign of life every 5 seconds. */
export const LONGEST_SILENCE = 20_000;

/** Returns a time of K01 by the clock of this device. */
export type Clock = (time: string) => Date;

/**
 * Returns what makes times of K01 into times of this device. Its clock can be wrong, and then a
 * person would see that ten minutes are over that are not. A time that is still to come never
 * looks later than it is, because the answer needed a moment.
 */
export function clockOf(now: string, asked: number): Clock {
  const shift = asked - Date.parse(now);
  return (time) => new Date(Date.parse(time) + shift);
}
