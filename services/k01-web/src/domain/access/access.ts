// Whether somebody is signed in, and the way there and back (K01 LLD part 4, 2 and 3).

import { Changing } from "../changing.ts";
import type { Count } from "../messages/inbox.ts";
import { type Trouble, troubleIn } from "../trouble.ts";
import { type Memory, SignIn } from "./sign-in.ts";
import type { Standstill } from "./standstill.ts";
import { type News, Watch } from "./watch.ts";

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
  /** The connection to the IDM over which they have signed in, if their sign-in named one. */
  readonly connection?: string;
  /** What stands still for the person. */
  readonly halted: readonly Standstill[];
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
      /**
       * Why the person has not signed out although they wanted to. Whether they are still signed in
       * is only certain while the watch knows the area of the session.
       */
      readonly notOut?: Trouble;
    }
  /** The session is over for this page, and K01 has still to end it. */
  | { readonly kind: "leaving" }
  | {
      readonly kind: "signed_out";
      readonly why: SignedOut;
      /** Whether a link has chosen the connection over which the next sign-in goes. */
      readonly isFromLink?: true;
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
  /**
   * Ends the session if its time is over by the clock of K01. Returns whether there is none any
   * more; if not, a session goes on, of this page or of a later sign-in.
   */
  endIfOver(): Promise<boolean>;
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

/** What K01 has said about a session. Without one and without a trouble there is none. */
interface Found {
  readonly session?: Session;
  readonly trouble?: Trouble;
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
      signedInOver: (connection) => {
        this.#signIn.succeed(connection);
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
      } else if (this.#signIn.mayLead()) {
        this.signIn();
      } else {
        this.#signIn.fail();
        const chosen = this.#signIn.isFromLink && { isFromLink: true as const };
        this.state.set({ kind: "signed_out", why: "no_session", ...chosen });
      }
    }
  }

  /** Returns the area that the page shows. Without a session there is none, and nothing to do. */
  area(): string {
    const state = this.state.now();
    if (state.kind !== "signed_in") {
      throw new Error("nobody is signed in on this page");
    }
    return state.session.area;
  }

  /** Leaves for the sign-in, which leads back to the page that is open. */
  signIn(): void {
    const connection = this.#signIn.begin();
    this.#tab.leaveFor(this.#sessions.signInAddress(this.#tab.page(), connection));
  }

  /** Leaves for the sign-in, but not over the connection that a link has named. */
  signInAnotherWay(): void {
    this.#signIn.forgetLink();
    this.signIn();
  }

  /**
   * Ends the session. If that does not work, K01 may have ended it all the same, so the watch finds
   * out before anybody says that the person is still signed in.
   */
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
      this.state.set({ ...state, notOut: trouble });
      this.watch.lookInDoubt();
    }
  }

  /**
   * Goes on in another area. The application begins anew then, because everything in it belongs to
   * the area before (I-15). Returns what did not work. The person is not always still in the area
   * before then: the watch knows whether that is known.
   */
  chooseArea(area: string): Promise<Trouble | undefined> {
    return this.watch.changeArea(() => this.#sessions.choose(area));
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
      void this.endAgain();
      void this.#lookForSession();
    }
  }

  /** Tries again to end a session at K01 of which nobody has confirmed the end. */
  async endAgain(): Promise<void> {
    if (this.#isUnconfirmed()) {
      await this.#makeSure();
    }
  }

  /**
   * Ends a session whose time is over at K01 too. A question of this page can still be under way
   * there, and its token would let the session go on after the person has read that it is over.
   */
  async #close(): Promise<void> {
    this.#sessions.hold();
    this.state.set({ kind: "leaving" });
    await this.#makeSure();
  }

  /** Goes by what K01 says about a session that is over for this page. */
  async #makeSure(): Promise<void> {
    const { session, trouble } = await this.#endIfOver();
    const isUnconfirmed = this.#isUnconfirmed();
    if (!isUnconfirmed && this.state.now().kind !== "leaving") {
      return;
    }
    if (session !== undefined) {
      this.#open(session);
    } else if (trouble === undefined) {
      this.#leave("ended");
    } else if (isUnconfirmed) {
      this.state.set({ kind: "signed_out", why: "unconfirmed", trouble });
    } else {
      this.#leave("unconfirmed", trouble);
    }
  }

  /** Ends the session at K01 if its time is over. If one goes on, in another tab, this finds it. */
  async #endIfOver(): Promise<Found> {
    try {
      if (await this.#sessions.endIfOver()) {
        return {};
      }
    } catch (thrown) {
      return { trouble: troubleIn(thrown) };
    }
    return this.#find();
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

  /** Asks K01 for a session. */
  async #find(): Promise<Found> {
    try {
      return { session: await this.#sessions.current() };
    } catch (thrown) {
      const trouble = troubleIn(thrown);
      return trouble.text === "sign_in" ? {} : { trouble };
    }
  }

  #open(session: Session): void {
    this.#signIn.succeed(session.connection);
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
