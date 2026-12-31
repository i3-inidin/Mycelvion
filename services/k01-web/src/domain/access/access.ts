// Whether somebody is signed in, and the way there and back (K01 LLD part 4, 2 and 3).

import { Changing } from "../changing.ts";
import { type Trouble, troubleIn } from "../trouble.ts";

/** What the application knows about a session. */
export interface Session {
  /** The area in which the person works. */
  readonly area: string;
  /** All areas of the person. */
  readonly areas: readonly string[];
}

/** Why nobody is signed in: the person has left, or a sign-in has not led to a session. */
export type SignedOut = "left" | "no_session";

/** What there is to show. */
export type AccessState =
  | { readonly kind: "starting" }
  | {
      readonly kind: "signed_in";
      readonly session: Session;
      /** Why the person is still signed in although they wanted to leave. */
      readonly stillIn?: Trouble;
    }
  | { readonly kind: "signed_out"; readonly why: SignedOut }
  | { readonly kind: "failed"; readonly trouble: Trouble };

/** What K01 does for this part. Whatever does not work is a Trouble. */
export interface Sessions {
  /** Returns the session of this browser. */
  current(): Promise<Session>;
  /** Ends the session. */
  end(): Promise<void>;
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
}

/** Leads people into the application and out of it. */
export class Access {
  /** What there is to show now. */
  readonly state = new Changing<AccessState>({ kind: "starting" });
  readonly #sessions: Sessions;
  readonly #tab: Tab;

  constructor(sessions: Sessions, tab: Tab) {
    this.#sessions = sessions;
    this.#tab = tab;
  }

  /**
   * Asks for the session. Without one it leads the person to the sign-in, but only once: if they
   * come back and there is still none, they would go in a circle.
   */
  async enter(): Promise<void> {
    this.state.set({ kind: "starting" });
    try {
      const session = await this.#sessions.current();
      this.#tab.keepSignIn(false);
      this.state.set({ kind: "signed_in", session });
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
    this.state.set({ kind: "signed_out", why: "left" });
  }
}
