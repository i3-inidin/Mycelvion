// The halts that a person may see, and what they do with them (K01 LLD part 4, 3.3).

import { Changing } from "../changing.ts";
import { Trouble, troubleIn, type TroubleText } from "../trouble.ts";
import { groupOf, type Halt, hasSpoken, waitsUntil } from "./halt.ts";
import type { Act, BookState, Failure, Found, Halts } from "./halts.ts";
import { Ordering } from "./ordering.ts";
import type { Consent } from "./release.ts";

/** Who has to do with what becomes of halts. */
export interface Neighbours {
  /** A halt has changed, as far as the person has to do with it. */
  changed(): void;
  /** Returns what to tell the person, who can be in another area by now than the page shows. */
  explain(trouble: Trouble): Promise<Trouble>;
}

/** Milliseconds after which the book looks when a time is over. K14 may need a moment for it. */
const MARGIN = 1_000;

/**
 * After these the halt can be another one than the page shows: nobody has said whether K14 has done
 * what the person wanted, or somebody else has done something.
 */
const UNSURE: ReadonlySet<TroubleText> = new Set([
  "no_connection",
  "halts_unknown",
  "reload",
  "being_looked_at",
  "halt_changed",
  "another_person",
]);

/** With these K14 has refused what the person wanted, so nothing has come of it. */
const REFUSED: ReadonlySet<TroubleText> = new Set(["halt_changed", "another_person"]);

const EMPTY: BookState = {
  found: undefined,
  rights: undefined,
  isLooking: false,
  lapsed: [],
  missed: undefined,
  open: undefined,
  failure: undefined,
  success: undefined,
};

/** The halts as a person sees them. It only looks when somebody wants it, or a time has run out. */
export class HaltBook {
  /** What there is to show now. */
  readonly state = new Changing<BookState>(EMPTY);
  /** What the person wants to halt. */
  readonly ordering: Ordering;
  /** The pseudonym of the person. */
  readonly person: string;
  readonly #halts: Halts;
  readonly #neighbours: Neighbours;
  #isOpen = false;
  /** How many times something has changed that the application has learned outside of a look. */
  #changes = 0;
  #timer: ReturnType<typeof setTimeout> | undefined;

  constructor(halts: Halts, person: string, neighbours: Neighbours) {
    this.#halts = halts;
    this.#neighbours = neighbours;
    this.person = person;
    this.ordering = new Ordering({
      send: (order, key) => this.#ask(() => halts.order(order, key)),
      take: (halt) => {
        this.#take(halt);
        this.#wait();
      },
    });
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

  /** Looks for the halts anew, because the person wants to. What is there stays until then. */
  async look(): Promise<void> {
    if (this.state.now().open === undefined) {
      // How it stands, the halts themselves say now.
      this.#change({ failure: undefined, success: undefined });
    }
    await this.#lookAgain();
  }

  /** Confirms a halt of the installation as the second person. It is the one on the page. */
  async confirm(seen: Halt): Promise<void> {
    const { id: halt, revision } = seen;
    await this.#act({ kind: "confirm", halt, revision }, () => this.#halts.confirm(seen));
  }

  /**
   * Ends a halt, or agrees to its end if it takes two people. The consent is only about the halt
   * that the person has seen, so nothing looks for a newer one before.
   */
  async release(seen: Halt, consent: Consent): Promise<void> {
    const { id: halt, revision } = seen;
    await this.#act({ kind: "release", halt, revision }, () => this.#halts.release(seen, consent));
  }

  async #lookAgain(): Promise<void> {
    if (this.state.now().isLooking) {
      return;
    }
    this.#change({ isLooking: true });
    let changes: number;
    do {
      // What the person does meanwhile may be missing in the answer.
      changes = this.#changes;
      await this.#lookOnce(changes);
    } while (changes !== this.#changes);
    this.#change({ isLooking: false });
    this.#wait();
  }

  async #lookOnce(changes: number): Promise<void> {
    const isRefused = await this.#askForRights();
    if (isRefused) {
      return;
    }
    const { found, missed } = await this.#readAll();
    if (missed?.text === "not_allowed") {
      this.#change({ found: undefined, missed });
    } else if (changes === this.#changes) {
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
      // Without an answer the page offers everything, and K14 decides about it.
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

  /** Does one thing after the other. A look that is under way holds nothing back. */
  async #act(act: Act, work: () => Promise<Halt>): Promise<void> {
    if (this.state.now().open !== undefined) {
      return;
    }
    this.#change({ open: act, failure: undefined, success: undefined });
    try {
      this.#succeed(act, await this.#ask(work));
    } catch (thrown) {
      await this.#fail(act, troubleIn(thrown));
    }
    this.#wait();
  }

  /** Asks for something, and finds out more about it if K01 has refused it. */
  async #ask<T>(work: () => Promise<T>): Promise<T> {
    try {
      return await work();
    } catch (thrown) {
      throw await this.#neighbours.explain(troubleIn(thrown));
    }
  }

  #succeed(act: Act, halt: Halt): void {
    this.#take(halt);
    this.#change({ open: undefined, success: { act, halt } });
  }

  /**
   * Finds out what holds after something has not worked. The answer can be lost although K14 has
   * done what the person wanted, and a repeat would only say that the halt has changed.
   */
  async #fail(act: Act, trouble: Trouble): Promise<void> {
    const { text } = trouble;
    const halt = UNSURE.has(text) ? await this.#read(act.halt) : undefined;
    if (halt !== undefined && this.#isDone(act, halt)) {
      this.#succeed(act, halt);
      return;
    }
    if (halt !== undefined) {
      this.#take(halt);
    }
    this.#change({ open: undefined, failure: { act, trouble, known: knownOf(act, text, halt) } });
  }

  /** Tells whether a halt shows that this person has done what they wanted. */
  #isDone({ kind }: Act, halt: Halt): boolean {
    return kind === "confirm"
      ? halt.state !== "pending" && halt.authors[1] === this.person
      : halt.state !== "pending" && hasSpoken(halt, this.person);
  }

  /** Returns a halt as it is now, or nothing if nobody can say it. */
  async #read(halt: string): Promise<Halt | undefined> {
    try {
      return await this.#halts.read(halt);
    } catch (thrown) {
      troubleIn(thrown);
      return undefined;
    }
  }

  /** Puts a halt in its place, or before all others if it is a new one. */
  #take(halt: Halt): void {
    this.#changes += 1;
    const { found } = this.state.now();
    const { halts, asOf, isComplete } = found ?? { halts: [], asOf: new Date(), isComplete: false };
    const isKnown = halts.some(({ id }) => id === halt.id);
    const now = isKnown
      ? halts.map((each) => (each.id === halt.id ? halt : each))
      : [halt, ...halts];
    const lapsed = this.#lapsedIn(now);
    this.#change({ found: { halts: now, asOf, isComplete }, lapsed });
    this.#neighbours.changed();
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
      this.#timer = setTimeout(
        () => {
          void this.#lookAgain();
        },
        next - now + MARGIN,
      );
    }
  }

  #change(changes: Partial<BookState>): void {
    this.state.set({ ...this.state.now(), ...changes });
  }
}

/** Returns what is known after something has not worked, perhaps with the halt as it is now. */
function knownOf(act: Act, text: TroubleText, now: Halt | undefined): Failure["known"] {
  if (REFUSED.has(text) || !UNSURE.has(text)) {
    return "not_done";
  }
  if (now === undefined) {
    return "nothing";
  }
  // A halt that has come back does not show any more that somebody had agreed to its end.
  return now.revision === act.revision ? "not_done" : "changed_since";
}
