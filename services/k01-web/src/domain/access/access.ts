// Whether somebody is signed in, and the way there and back (K01 LLD part 4, 2 and 3).

import { Changing } from "../changing.ts";
import type { Count } from "../messages/inbox.ts";
import { type Trouble, troubleIn } from "../trouble.ts";
import { Watch } from "./watch.ts";

/** When a session ends if nobody does anything. */
export interface End {
  /** The time by the clock of this device. */
  readonly at: Date;
  /** Whether the session cannot go on for longer, whatever anybody does. */
  readonly isFinal: boolean;
}

/** What the application knows about a session. */
export interface Session {
  /** The pseudonym of the person. */
  readonly person: string;
  /** The area in which the person works. */
  readonly area: string;
  /** All areas of the person. */
  readonly areas: readonly string[];
  readonly end: End;
}

/** What a look finds out for which nobody has done anything. */
export interface Glance {
  readonly session: Session;
  /** How many messages wait for the person. */
  readonly count: Count;
}

/**
 * Why nobody is signed in: the person has left, the session has ended without them, it has ended
 * here but K01 has not confirmed that, or a sign-in has not led to one.
 */
export type SignedOut = "left" | "ended" | "unconfirmed" | "no_session";

/** What there is to show. */
export type AccessState =
  | { readonly kind: "starting" }
  | {
      readonly kind: "signed_in";
      readonly session: Session;
      /** Why the person is still signed in although they wanted to leave. */
      readonly stillIn?: Trouble;
    }
  /** The session is over for this page, and K01 has still to end it. */
  | { readonly kind: "leaving" }
  | {
      readonly kind: "signed_out";
      readonly why: SignedOut;
      /** What did not work on the way out. */
      readonly trouble?: Trouble;
    }
  | { readonly kind: "failed"; readonly trouble: Trouble };

/** What K01 does for this part. Whatever does not work is a Trouble. */
export interface Sessions {
  /** Returns the session of this browser. */
  current(): Promise<Session>;
  /** Looks at the session in between. It does not live longer because of that. */
  glance(): Promise<Glance>;
  /** Goes on with the session, because the person wants to. */
  goOn(): Promise<Session>;
  /** Ends the session. */
  end(): Promise<void>;
  /** Forgets what is left of a session that has ended by itself. */
  forget(): void;
  /** Returns the address at which a sign-in begins that ends at a page of this application. */
  signInAddress(page: string): string;
}

/** What the browser does for this part. */
export interface Tab {
  /** Returns the page that is open, as a path. */
  page(): string;
  /** Leaves the application for an address. */
  leaveFor(address: string): void;
  /** Tells whether a sign-in has begun in this tab and no session has come of it so far. */
  hasBegunSignIn(): boolean;
  /** Keeps whether a sign-in has begun, also while the application is not open. */
  keepSignIn(begun: boolean): void;
  /** Tells the other tabs of the application that something about the session has changed. */
  tellOthers(): void;
}

/** Leads people into the application and out of it. */
export class Access {
  /** What there is to show now. */
  readonly state = new Changing<AccessState>({ kind: "starting" });
  /** The watch over the session, as long as there is one. */
  readonly watch: Watch;
  readonly #sessions: Sessions;
  readonly #tab: Tab;

  constructor(sessions: Sessions, tab: Tab) {
    this.#sessions = sessions;
    this.#tab = tab;
    this.watch = new Watch(sessions, {
      over: () => {
        void this.#close();
      },
      changed: () => {
        void this.enter();
      },
      goesOn: () => {
        tab.tellOthers();
      },
    });
  }

  /**
   * Asks for the session. Without one it leads the person to the sign-in, but only once: if they
   * come back and there is still none, they would go in a circle.
   */
  async enter(): Promise<void> {
    this.watch.stop();
    this.state.set({ kind: "starting" });
    try {
      const session = await this.#sessions.current();
      const isNew = this.#tab.hasBegunSignIn();
      this.#tab.keepSignIn(false);
      this.state.set({ kind: "signed_in", session });
      this.watch.begin(session);
      if (isNew) {
        this.#tab.tellOthers();
      }
    } catch (thrown) {
      const trouble = troubleIn(thrown);
      if (trouble.text !== "sign_in") {
        this.state.set({ kind: "failed", trouble });
      } else if (this.#tab.hasBegunSignIn()) {
        this.#tab.keepSignIn(false);
        this.state.set({ kind: "signed_out", why: "no_session" });
      } else {
        this.signIn();
      }
    }
  }

  /** Leaves for the sign-in, which leads back to the page that is open. */
  signIn(): void {
    this.#tab.keepSignIn(true);
    this.#tab.leaveFor(this.#sessions.signInAddress(this.#tab.page()));
  }

  /** Ends the session. If that does not work, the person learns that they are still signed in. */
  async signOut(): Promise<void> {
    const before = this.state.now();
    if (before.kind !== "signed_in") {
      return;
    }
    try {
      await this.#sessions.end();
    } catch (thrown) {
      const trouble = troubleIn(thrown);
      // Whoever has no session any more has what they wanted.
      if (trouble.text !== "sign_in") {
        this.state.set({ ...before, stillIn: trouble });
        return;
      }
    }
    this.#leave("left");
  }

  /**
   * Ends a session whose time is over at K01 too. A question of this page can still be under way
   * there, and its token would let the session go on after the person has read that it is over.
   */
  async #close(): Promise<void> {
    this.state.set({ kind: "leaving" });
    let trouble: Trouble | undefined;
    try {
      await this.#sessions.end();
    } catch (thrown) {
      trouble = troubleIn(thrown);
    }
    if (this.state.now().kind !== "leaving") {
      return;
    }
    if (trouble === undefined || trouble.text === "sign_in") {
      this.#leave("ended");
    } else if (trouble.text === "reload") {
      // K01 does not take the proof of this session: somebody has signed in anew.
      await this.enter();
    } else {
      this.#leave("unconfirmed", trouble);
    }
  }

  /** Takes everything away that belongs to the session, here and in every other tab. */
  #leave(why: SignedOut, trouble?: Trouble): void {
    this.watch.stop();
    this.#sessions.forget();
    this.state.set({ kind: "signed_out", why, ...(trouble !== undefined && { trouble }) });
    this.#tab.tellOthers();
  }
}
