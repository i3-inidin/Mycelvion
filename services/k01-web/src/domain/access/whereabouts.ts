// What the application knows about the area in which the person is. As long as it does not know it,
// it sends nothing that belongs to an area, because K01 takes everything for the one of now (I-15).

import { Changing } from "../changing.ts";

/**
 * Known is the area of the session, unless K01 is working on another one, or may have changed it
 * without this page having heard so.
 */
export type AreaState = "known" | "changing" | "unknown";

/** What the application knows about the area in which the person is. */
export class Whereabouts {
  /** How it stands now. */
  readonly state = new Changing<AreaState>("known");
  /** Changes with every session that begins on this page. */
  #session = 0;

  /** Begins with a session that K01 has just described. */
  begin(): void {
    this.#session += 1;
    this.state.set("known");
  }

  /** Notes that K01 may have changed the area. While it is asked for that, nothing else counts. */
  doubt(): void {
    if (this.state.now() === "known") {
      this.state.set("unknown");
    }
  }

  /** Notes that K01 has just named the area again. While it changes it, that can be out of date. */
  confirm(): void {
    if (this.state.now() === "unknown") {
      this.state.set("known");
    }
  }

  /** Tells whether the person is in the area of the session for sure. */
  isKnown(): boolean {
    return this.state.now() === "known";
  }

  /**
   * Waits until the person is in the area of this session for sure. If they are in another one, a
   * new session begins on this page, and the wait only ends when the signal aborts it.
   */
  async whenKnown(signal: AbortSignal): Promise<void> {
    const session = this.#session;
    while (session !== this.#session || !this.isKnown()) {
      signal.throwIfAborted();
      await this.#news(signal);
      signal.throwIfAborted();
    }
  }

  /** Waits for the next change, or for the end of the wait. */
  async #news(signal: AbortSignal): Promise<void> {
    const { promise, resolve } = Promise.withResolvers<undefined>();
    const go = (): void => {
      resolve(undefined);
    };
    const unfollow = this.state.follow(go);
    signal.addEventListener("abort", go);
    await promise;
    unfollow();
    signal.removeEventListener("abort", go);
  }
}
