// The watch over a session while the person does nothing: whether it goes on, and its end in time
// (K01 LLD 2.1, and part 4, 3).

import { Changing } from "../changing.ts";
import type { Count } from "../messages/inbox.ts";
import { Trouble, troubleIn, type TroubleText } from "../trouble.ts";
import type { Session, Sessions } from "./access.ts";
import { isSame, type Standstill } from "./standstill.ts";
import { Whereabouts } from "./whereabouts.ts";

/** Milliseconds between two looks as long as the end is far away. */
const LOOK_EVERY = 60_000;

/** Milliseconds before the end at which the person learns of it. */
const WARNING = 120_000;

/**
 * Milliseconds between two looks after that, because another tab can have gone on with the session,
 * and as long as nobody knows in which area the person is.
 */
const LOOK_OFTEN = 10_000;

/** Milliseconds for which K01 can still say after the end that the session goes on. */
const GRACE = 5_000;

/** Milliseconds for which another tab waits at most for K01 when it goes on with the session. */
const OTHERS = 30_000;

/**
 * What K01 says to somebody who wants something of an area in which they are not: that they may not
 * do it, or that there is no such thing.
 */
const REFUSALS: ReadonlySet<TroubleText> = new Set(["not_allowed", "check_input"]);

/** Milliseconds by which a timer can be early or late against the clock. */
const MARGIN = 1_000;

/**
 * What tabs tell each other: that K01 is asked to go on with the session, or that something has
 * changed. How it stands with the session, every tab asks K01 itself.
 */
export type News = "going_on" | "changed";

/** What there is to show about the end of the session. */
export type WatchState =
  | { readonly kind: "quiet" }
  | {
      readonly kind: "ending";
      readonly at: Date;
      /** Whether the person can do nothing about it. */
      readonly isFinal: boolean;
      /** Whether the person wants to go on and K01 has not answered yet. */
      readonly isGoingOn: boolean;
      /** Why the person could not go on so far. */
      readonly trouble?: Trouble;
    }
  /** The time is over, and K01 has not said yet whether the session is. Nothing may be seen. */
  | { readonly kind: "checking" };

/** What a look has found out about the messages; nothing if it did not work. */
export interface Glimpse {
  readonly count: Count | undefined;
  /** When the application asked. */
  readonly asked: Date;
}

/** Who has to know what the watch finds out. */
export interface Guard {
  /** The time of the session is over, or K01 knows of none. */
  over(): void;
  /** The session belongs to somebody else now, or has gone on in another area. */
  changed(): void;
  /** The person has signed in anew in another tab, over another connection or without a name. */
  signedInOver(connection: string | undefined): void;
  /** The other tabs have to know something. */
  tell(news: News): void;
}

/** One session under watch. An answer that belongs to an earlier one counts no more. */
interface Round {
  /** The session as K01 has described it last. */
  session: Session;
  timer?: ReturnType<typeof setTimeout>;
  isLooking: boolean;
  /** Whether something has happened since the look began, so that its answer can be out of date. */
  hasNews: boolean;
  /** How many answers are still to come that let the session go on. */
  open: number;
  /** Until when another tab may wait for the answer to the same wish. */
  othersUntil: number;
  /** Why the person could not go on the last time. */
  trouble?: Trouble | undefined;
  /** Whether the page stays although the person is in another area, until they have decided. */
  isStaying: boolean;
}

/** Watches over the session. A look never lets it live longer; only the person can do that. */
export class Watch {
  /** What there is to show now. */
  readonly state = new Changing<WatchState>({ kind: "quiet" });
  /** What the last look has found out about the messages. */
  readonly glimpse = new Changing<Glimpse | undefined>(undefined);
  /** What is known about the area in which the person is. */
  readonly area = new Whereabouts();
  /** The area in which the person is, as long as the page stays although it shows another one. */
  readonly elsewhere = new Changing<string | undefined>(undefined);
  /** What stands still for the person, as far as K01 has said it last. */
  readonly halted = new Changing<readonly Standstill[]>([]);
  readonly #sessions: Sessions;
  readonly #guard: Guard;
  /** Undefined if there is nothing to watch over. */
  #round: Round | undefined;

  constructor(sessions: Sessions, guard: Guard) {
    this.#sessions = sessions;
    this.#guard = guard;
  }

  /** Begins to watch over a session that K01 has just described. */
  begin(session: Session): void {
    this.stop();
    const isQuiet = { isLooking: false, hasNews: false, isStaying: false };
    const round: Round = { session, ...isQuiet, open: 0, othersUntil: 0 };
    this.#round = round;
    this.area.begin();
    this.halted.set(session.halted);
    this.#show(round);
    this.#wait(round);
  }

  /** Ends the watch, and forgets what it knows. */
  stop(): void {
    clearTimeout(this.#round?.timer);
    this.#round = undefined;
    this.state.set({ kind: "quiet" });
    this.glimpse.set(undefined);
    this.elsewhere.set(undefined);
    this.halted.set([]);
  }

  /** Looks at once, because the person or the connection is back, or something has changed. */
  wake(): void {
    const round = this.#round;
    if (round === undefined) {
      return;
    }
    round.hasNews = round.isLooking;
    if (this.state.now().kind === "checking") {
      void this.#look(round);
    } else {
      this.#act(round);
    }
  }

  /** Looks at once, and until K01 has named the session again, nobody knows how it stands. */
  lookInDoubt(): void {
    this.area.doubt();
    this.wake();
  }

  /** Goes by what another tab has told. While it goes on with the session, nothing ends it here. */
  hear(news: News): void {
    const round = this.#round;
    if (round !== undefined) {
      round.othersUntil = news === "going_on" ? Date.now() + OTHERS : 0;
      if (news === "changed") {
        this.lookInDoubt();
      } else {
        this.wake();
      }
    }
  }

  /** Goes on with the session, because the person wants to. */
  async goOn(): Promise<void> {
    const round = this.#round;
    if (round === undefined || round.open > 0 || this.state.now().kind !== "ending") {
      return;
    }
    round.trouble = undefined;
    const trouble = await this.waitFor(() => this.#sessions.goOn());
    if (trouble !== undefined && this.#round === round) {
      round.trouble = trouble;
      this.#show(round);
    }
  }

  /**
   * Goes to another area, and returns why it did not work. Whatever K01 has said, the watch looks
   * then; if it has said nothing that anybody understands, nobody knows the area until that look.
   */
  async changeArea(work: () => Promise<Session>): Promise<Trouble | undefined> {
    const round = this.#round;
    const { state } = this.area;
    const before = state.now();
    state.set("changing");
    const trouble = await this.waitFor(async () => {
      const session = await work();
      if (round !== undefined) {
        // The person has decided where to go on.
        round.isStaying = false;
      }
      return session;
    });
    if (this.#round !== round) {
      return trouble;
    }
    // A refusal says nothing about a wish before it whose answer got lost.
    const isKnown = before === "known" && trouble?.leavesOpen !== true;
    state.set(isKnown ? "known" : "unknown");
    this.wake();
    return trouble;
  }

  /**
   * Finds out whether K01 has refused something only because the person is in another area by now.
   * Another tab can have changed it without this page having heard so. Then the page stays as it
   * is, so that nothing is lost of what the person wanted there. Returns what to tell them.
   */
  async explain(trouble: Trouble): Promise<Trouble> {
    const round = this.#round;
    if (round === undefined || !REFUSALS.has(trouble.text)) {
      return trouble;
    }
    round.isStaying = true;
    try {
      const { session } = await this.#sessions.glance();
      round.hasNews = round.isLooking;
      this.#take(round, session);
    } catch (thrown) {
      // Without an answer nothing more is known than that K01 has refused it.
      troubleIn(thrown);
    }
    if (this.#round === round && this.elsewhere.now() !== undefined) {
      return new Trouble("other_area", trouble.reference, trouble);
    }
    round.isStaying = false;
    return trouble;
  }

  /** Goes on in the area in which the person is by now, for which the application begins anew. */
  goOnElsewhere(): void {
    if (this.#round !== undefined && this.elsewhere.now() !== undefined) {
      this.stop();
      this.#guard.changed();
    }
  }

  /**
   * Waits for something that lets the session go on, and goes by what K01 says then. Until K01 has
   * answered, nothing else ends the watch: it may have asked for the new token in time and still
   * wait for it. Returns why it did not work.
   */
  async waitFor(work: () => Promise<Session>): Promise<Trouble | undefined> {
    const round = this.#round;
    if (round === undefined) {
      return undefined;
    }
    let trouble: Trouble | undefined;
    round.open += 1;
    this.#show(round);
    this.#guard.tell("going_on");
    try {
      const session = await work();
      round.open -= 1;
      round.hasNews = round.isLooking;
      this.#take(round, session);
    } catch (thrown) {
      trouble = troubleIn(thrown);
      round.open -= 1;
      this.#miss(round, trouble);
    }
    // The others wait for this, whatever has come of it.
    this.#guard.tell("changed");
    return trouble;
  }

  /** Does what is due now. */
  #act(round: Round): void {
    if (leftOf(round) > 0) {
      if (round.isLooking) {
        // K01 takes its time, but the end does not wait for that.
        this.#show(round);
      }
    } else if (this.state.now().kind !== "checking") {
      this.state.set({ kind: "checking" });
    } else if (!isAwaited(round)) {
      this.#end(round);
      return;
    }
    this.#wait(round);
    void this.#look(round);
  }

  /** Asks K01 how it stands, unless it is asked already. */
  async #look(round: Round): Promise<void> {
    if (round.isLooking) {
      return;
    }
    round.isLooking = true;
    const asked = new Date();
    try {
      const { session, count } = await this.#sessions.glance();
      if (!round.hasNews && this.#take(round, session)) {
        this.glimpse.set({ count, asked });
      }
    } catch (thrown) {
      const trouble = troubleIn(thrown);
      if (!round.hasNews) {
        this.#miss(round, trouble);
        this.#missCount(round, asked);
      }
    } finally {
      round.isLooking = false;
    }
    if (round.hasNews && this.#round === round) {
      round.hasNews = false;
      await this.#look(round);
    }
  }

  /** Goes by what K01 has said last. Returns whether that is still about the same session. */
  #take(round: Round, session: Session): boolean {
    if (this.#round !== round) {
      return false;
    }
    const { person, area, connection } = round.session;
    const isElsewhere = session.area !== area;
    if (session.person !== person || (isElsewhere && !round.isStaying)) {
      this.stop();
      this.#guard.changed();
      return false;
    }
    if (session.end.at.getTime() > round.session.end.at.getTime() + MARGIN) {
      // Somebody has gone on with the session, so nothing stands in the way any more.
      round.trouble = undefined;
    }
    round.session = { ...session, area };
    if (session.connection !== connection) {
      this.#guard.signedInOver(session.connection);
    }
    this.elsewhere.set(isElsewhere ? session.area : undefined);
    if (isElsewhere) {
      this.area.doubt();
    } else {
      this.area.confirm();
    }
    if (!isSame(this.halted.now(), session.halted)) {
      this.halted.set(session.halted);
    }
    this.#show(round);
    this.#wait(round);
    return true;
  }

  /**
   * Goes on without an answer of K01. When the time is over, the end waits a little for one: a
   * device that has just woken up has no connection yet.
   */
  #miss(round: Round, trouble: Trouble): void {
    // While somebody goes on with the session, the answer to that wish decides.
    if (trouble.text === "sign_in" && !isAwaited(round)) {
      this.#end(round);
    } else if (this.#round === round) {
      this.#show(round);
    }
  }

  #missCount(round: Round, asked: Date): void {
    if (this.#round === round) {
      this.glimpse.set({ count: undefined, asked });
    }
  }

  #end(round: Round): void {
    if (this.#round === round) {
      this.stop();
      this.#guard.over();
    }
  }

  /** Shows how it stands with the end. What is beyond it is not for here. */
  #show(round: Round): void {
    const left = leftOf(round);
    if (left > WARNING) {
      this.state.set({ kind: "quiet" });
    } else if (left > 0) {
      const { open, trouble } = round;
      const { at, isFinal } = round.session.end;
      const why = trouble !== undefined && { trouble };
      this.state.set({ kind: "ending", at, isFinal, isGoingOn: open > 0, ...why });
    }
  }

  /** Waits until something is due again. */
  #wait(round: Round): void {
    const left = leftOf(round);
    const others = round.othersUntil - Date.now();
    let wait = others > 0 ? Math.min(GRACE, others) : GRACE;
    if (left > WARNING) {
      const often = this.area.isKnown() ? LOOK_EVERY : LOOK_OFTEN;
      wait = Math.min(often, left - WARNING + MARGIN);
    } else if (left > 0) {
      wait = Math.min(LOOK_OFTEN, left);
    }
    clearTimeout(round.timer);
    round.timer = setTimeout(() => {
      this.#act(round);
    }, wait);
  }
}

/** Returns for how many milliseconds a session goes on if nobody does anything. */
function leftOf({ session }: Round): number {
  return session.end.at.getTime() - Date.now();
}

/** Tells whether K01 still has to answer the wish to go on, in this tab or in another one. */
function isAwaited({ open, othersUntil }: Round): boolean {
  return open > 0 || Date.now() < othersUntil;
}
