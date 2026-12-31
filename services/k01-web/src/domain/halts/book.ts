// The halts that a person may see (K01 LLD part 4, 3.3).

import { Changing } from "../changing.ts";
import { Trouble, troubleIn } from "../trouble.ts";
import { groupOf, type Halt, waitsUntil } from "./halt.ts";
import type { BookState, Found, Halts } from "./halts.ts";

/** Milliseconds after which the book looks when a time is over. K14 may need a moment for it. */
const MARGIN = 1_000;

const EMPTY: BookState = {
  found: undefined,
  rights: undefined,
  isLooking: false,
  lapsed: [],
  missed: undefined,
};

/** The halts as a person sees them. It only looks when somebody wants it, or a time has run out. */
export class HaltBook {
  /** What there is to show now. */
  readonly state = new Changing<BookState>(EMPTY);
  /** The pseudonym of the person. */
  readonly person: string;
  readonly #halts: Halts;
  #isOpen = false;
  #timer: ReturnType<typeof setTimeout> | undefined;

  constructor(halts: Halts, person: string) {
    this.#halts = halts;
    this.person = person;
  }

  /** Begins to show the halts. */
  open(): void {
    this.#isOpen = true;
    void this.look();
  }

  /** Nobody sees them any more. */
  close(): void {
    this.#isOpen = false;
    clearTimeout(this.#timer);
  }

  /** Looks for the halts anew. What is there stays until then. */
  async look(): Promise<void> {
    if (this.state.now().isLooking) {
      return;
    }
    this.#change({ isLooking: true });
    await this.#lookOnce();
    this.#change({ isLooking: false });
    this.#wait();
  }

  async #lookOnce(): Promise<void> {
    const isRefused = await this.#askForRights();
    if (isRefused) {
      return;
    }
    const { found, missed } = await this.#readAll();
    if (missed?.text === "not_allowed") {
      this.#change({ found: undefined, missed });
    } else {
      // What was found before is better than nothing, but only as long as the page says its age.
      const lapsed = found && this.#lapsedIn(found.halts);
      this.#change({ missed, ...(found && { found }), ...(lapsed && { lapsed }) });
    }
  }

  /** Returns the halts to whose end somebody had agreed. K14 forgets it without a second person. */
  #lapsedIn(halts: readonly Halt[]): string[] {
    const { found, lapsed } = this.state.now();
    const agreed = (found?.halts ?? []).filter(
      (halt) => halt.state === "active" && groupOf(halt) === "waiting",
    );
    const before = new Set([...lapsed, ...agreed.map(({ id }) => id)]);
    return halts
      .filter(({ id, state, release }) => state === "active" && !release && before.has(id))
      .map(({ id }) => id);
  }

  /** Asks what the person may do. Returns whether they may do nothing at all with halts. */
  async #askForRights(): Promise<boolean> {
    try {
      this.#change({ rights: await this.#halts.rights() });
      return false;
    } catch (thrown) {
      const missed = troubleIn(thrown);
      const isRefused = missed.text === "not_allowed";
      // Without an answer the page still shows the halts, and says nothing about the rights.
      this.#change({ rights: undefined, ...(isRefused && { found: undefined, missed }) });
      return isRefused;
    }
  }

  /**
   * Reads all halts, from the newest to the oldest. In this order each of them comes once, whatever
   * happens to it meanwhile, and none in force is left out behind newer ones that are over.
   */
  async #readAll(): Promise<{ readonly found?: Found; readonly missed: Trouble | undefined }> {
    const asOf = new Date();
    const halts: Halt[] = [];
    try {
      let isLast = false;
      let isAnew = false;
      while (!isLast) {
        const page = await this.#halts.list(halts.at(-1)?.id);
        if (page !== undefined) {
          halts.push(...page.halts);
          ({ isLast } = page);
        } else if (isAnew) {
          throw new Trouble("try_again_later", undefined, new Error("the list began anew twice"));
        } else {
          // K14 has just deleted the halt after which the list was to go on (K14 LLD 3.2).
          halts.length = 0;
          isAnew = true;
        }
      }
      return { found: { halts, asOf, isComplete: true }, missed: undefined };
    } catch (thrown) {
      const missed = troubleIn(thrown);
      return { missed, ...(halts.length > 0 && { found: { halts, asOf, isComplete: false } }) };
    }
  }

  /**
   * Looks again when the time has run out in which a second person can agree: at most ten minutes
   * after somebody has done something. A look needs a token and so lets the session go on, so
   * nothing else makes the application look by itself.
   */
  #wait(): void {
    clearTimeout(this.#timer);
    const { found } = this.state.now();
    if (!this.#isOpen || found === undefined) {
      return;
    }
    const now = Date.now();
    const times = found.halts.map((halt) => waitsUntil(halt)?.getTime() ?? 0);
    const next = Math.min(...times.filter((time) => time > now));
    if (Number.isFinite(next)) {
      this.#timer = setTimeout(() => {
        void this.look();
      }, next - now + MARGIN);
    }
  }

  #change(changes: Partial<BookState>): void {
    this.state.set({ ...this.state.now(), ...changes });
  }
}
