// Whether somebody is signed in, and the way there and back (K01 LLD part 4, 2 and 3).

import { Changing } from "../changing.ts";
import type { Count } from "../messages/inbox.ts";
import { type Trouble, troubleIn } from "../trouble.ts";
import { type Memory, SignIn } from "./sign-in.ts";
import { type News, Watch } from "./watch.ts";

/** Milliseconds for which this page signs out again after the end, unless another tab has news. */
const OWN_END = 120_000;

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
  /** Goes on with the session in another area of the person. */
  choose(area: string): Promise<Session>;
  /** Ends the session. */
  end(): Promise<void>;
  /** Keeps to the session as it is now: an answer that still comes may be about another one. */
  hold(): void;
  /** Forgets what is left of a session that has ended, also if an answer about it still comes. */
  forget(): void;
  /**
   * Returns the address at which a sign-in begins that ends at a page of this application. Without
   * a connection K02 takes its first one.
   */
  signInAddress(page: string, connection: string | undefined): string;
}

/** What the browser does for this part. */
export interface Tab {
  /** Returns the page that is open, as a path. */
  page(): string;
  /** Leaves the application for an address. */
  leaveFor(address: string): void;
  /** What this tab can remember; undefined if the browser keeps nothing for this page. */
  readonly memory: Memory | undefined;
  /** Returns the connection that a link to this page has named, and takes it out of the address. */
  takeConnection(): string | undefined;
  /** Tells the other tabs of the application what has happened to the session. */
  tellOthers(news: News): void;
}

/** Leads people into the application and out of it. */
export class Access {
  /** What there is to show now. */
  readonly state = new Changing<AccessState>({ kind: "starting" });
  /** The watch over the session, as long as there is one. */
  readonly watch: Watch;
  readonly #sessions: Sessions;
  readonly #signIn: SignIn;
  readonly #tab: Tab;
  /** Until when the session that has ended here can only be the one of this page. */
  #ownUntil = 0;

  constructor(sessions: Sessions, tab: Tab) {
    this.#sessions = sessions;
    this.#signIn = new SignIn(tab.memory, tab.takeConnection());
    this.#tab = tab;
    this.watch = new Watch(sessions, {
      over: () => {
        void this.#close();
      },
      changed: () => {
        void this.enter();
      },
      tell: (news) => {
        tab.tellOthers(news);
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
      const isNew = this.#signIn.hasBegun;
      this.#open(session);
      if (isNew) {
        this.#tab.tellOthers("changed");
      }
    } catch (thrown) {
      const trouble = troubleIn(thrown);
      if (trouble.text !== "sign_in") {
        this.state.set({ kind: "failed", trouble });
      } else if (this.#signIn.hasBegun) {
        this.#signIn.fail();
        this.state.set({ kind: "signed_out", why: "no_session" });
      } else {
        this.signIn();
      }
    }
  }

  /** Leaves for the sign-in, which leads back to the page that is open. */
  signIn(): void {
    const connection = this.#signIn.begin();
    this.#tab.leaveFor(this.#sessions.signInAddress(this.#tab.page(), connection));
  }

  /** Ends the session. If that does not work, the person learns that they are still signed in. */
  async signOut(): Promise<void> {
    const before = this.state.now();
    if (before.kind !== "signed_in") {
      return;
    }
    const trouble = await this.#end();
    const state = this.state.now();
    if (state.kind !== "signed_in" || state.session !== before.session) {
      // The end of the session has come first, and says more than this answer.
      return;
    }
    if (trouble === undefined) {
      this.#leave("left");
    } else {
      this.state.set({ ...state, stillIn: trouble });
    }
  }

  /**
   * Goes on in another area. The application begins anew then, because everything in it belongs to
   * the area before (I-15). Returns why the person has to stay where they are, if they have to.
   */
  chooseArea(area: string): Promise<Trouble | undefined> {
    return this.watch.waitFor(() => this.#sessions.choose(area));
  }

  /** Finds out what has changed while nobody was at this tab or the device had no connection. */
  comeBack(): void {
    this.watch.wake();
    void this.endAgain();
  }

  /** Goes by what another tab has told. */
  hear(news: News): void {
    this.watch.hear(news);
    if (news === "changed") {
      this.#ownUntil = 0;
      void this.endAgain();
      void this.#lookForSession();
    }
  }

  /**
   * Tries again to end a session at K01 of which nobody has confirmed the end. After a while the
   * session may live on in another tab, so the application only ends it then if K01 knows none.
   */
  async endAgain(): Promise<void> {
    if (!this.#isUnconfirmed()) {
      return;
    }
    const found = Date.now() < this.#ownUntil ? undefined : await this.#find();
    if (!this.#isUnconfirmed()) {
      return;
    }
    if (found?.session !== undefined) {
      this.#open(found.session);
      return;
    }
    const trouble = found?.trouble ?? (await this.#end());
    if (this.#isUnconfirmed()) {
      await this.#conclude(trouble);
    }
  }

  /**
   * Ends a session whose time is over at K01 too. A question of this page can still be under way
   * there, and its token would let the session go on after the person has read that it is over.
   */
  async #close(): Promise<void> {
    this.#sessions.hold();
    this.#ownUntil = Date.now() + OWN_END;
    this.state.set({ kind: "leaving" });
    const trouble = await this.#end();
    if (this.state.now().kind === "leaving") {
      await this.#conclude(trouble);
    }
  }

  /** Goes by what K01 has said about the end of a session whose time is over. */
  async #conclude(trouble: Trouble | undefined): Promise<void> {
    if (trouble === undefined) {
      this.#leave("ended");
    } else if (trouble.text === "other_session") {
      await this.enter();
    } else if (this.#isUnconfirmed()) {
      this.state.set({ kind: "signed_out", why: "unconfirmed", trouble });
    } else {
      this.#leave("unconfirmed", trouble);
    }
  }

  /** Ends the session at K01. Whoever has none any more has what they wanted. */
  async #end(): Promise<Trouble | undefined> {
    try {
      await this.#sessions.end();
      return undefined;
    } catch (thrown) {
      const trouble = troubleIn(thrown);
      return trouble.text === "sign_in" ? undefined : trouble;
    }
  }

  /** Opens the application if somebody has signed in at another tab. */
  async #lookForSession(): Promise<void> {
    const before = this.state.now();
    if (before.kind !== "signed_out" || before.why === "unconfirmed") {
      return;
    }
    // Without an answer the page stays as it is, and what it says stays true.
    const { session } = await this.#find();
    if (session !== undefined && this.state.now() === before) {
      this.#open(session);
    }
  }

  /** Asks K01 for a session. Without one and without a trouble there is none. */
  async #find(): Promise<{ readonly session?: Session; readonly trouble?: Trouble }> {
    try {
      return { session: await this.#sessions.current() };
    } catch (thrown) {
      const trouble = troubleIn(thrown);
      return trouble.text === "sign_in" ? {} : { trouble };
    }
  }

  #open(session: Session): void {
    this.#signIn.succeed();
    this.state.set({ kind: "signed_in", session });
    this.watch.begin(session);
  }

  #isUnconfirmed(): boolean {
    const state = this.state.now();
    return state.kind === "signed_out" && state.why === "unconfirmed";
  }

  /** Takes everything away that belongs to the session, here and in every other tab. */
  #leave(why: SignedOut, trouble?: Trouble): void {
    this.watch.stop();
    if (why !== "unconfirmed") {
      // Until then the application needs the proof of the session to end it.
      this.#sessions.forget();
    }
    this.state.set({ kind: "signed_out", why, ...(trouble !== undefined && { trouble }) });
    this.#tab.tellOthers("changed");
  }
}
