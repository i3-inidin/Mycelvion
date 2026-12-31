// How long this application waits for K01. K01 gives up earlier, so its own error comes first.

/** Milliseconds until an answer is complete, or until a stream begins; K01 begins it at once. */
export const LONGEST_WAIT = 30_000;

/** Milliseconds for which a stream may be silent. K01 gives a sign of life every 5 seconds. */
export const LONGEST_SILENCE = 20_000;
