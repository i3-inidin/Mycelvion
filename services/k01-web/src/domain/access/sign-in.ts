// What a tab remembers about signing in while the application is not open (K01 LLD part 4, 2).

/** Keeps texts for one tab, also while another page is open in it. */
export interface Memory {
  read(name: string): string | undefined;
  /**
   * Keeps a text, or forgets it if there is none any more. The browser can refuse to keep anything;
   * what was there before stays then.
   */
  keep(name: string, text: string | undefined): void;
}

/** Says that a sign-in has begun of which no session has come so far. */
const BEGUN = "sign-in";
/** The connection that a link has named. It counts until there is a session. */
const NAMED = "connection-of-link";
/** The connection over which the person has signed in last, as K01 has named it. */
const USED = "connection";

/** The sign-ins of one tab, and over which connection to an IDM they go. */
export class SignIn {
  readonly #memory: Memory | undefined;
  /** What a link to this page has named, also if the browser does not keep it. */
  #named: string | undefined;

  /** Without a memory the browser keeps no cookies either, so no sign-in can lead anywhere. */
  constructor(memory: Memory | undefined, named: string | undefined) {
    this.#memory = memory;
    this.#named = named;
    if (named !== undefined) {
      memory?.keep(NAMED, named);
    }
  }

  /** Whether a sign-in has begun in this tab and no session has come of it so far. */
  get hasBegun(): boolean {
    return this.#memory === undefined || this.#memory.read(BEGUN) !== undefined;
  }

  /**
   * Returns whether the application may lead the person to a sign-in by itself, and notes that it
   * does. It may not if they have just come back from one without a session, nor if the tab cannot
   * note it: they would go in a circle.
   */
  mayLead(): boolean {
    if (this.hasBegun) {
      return false;
    }
    this.#memory?.keep(BEGUN, "begun");
    return this.hasBegun;
  }

  /** Begins a sign-in, and returns its connection. The first one has no name. */
  begin(): string | undefined {
    this.#memory?.keep(BEGUN, "begun");
    return this.#linked ?? this.#memory?.read(USED);
  }

  /** Whether a link has named the connection of the next sign-in. */
  get isFromLink(): boolean {
    return this.#linked !== undefined;
  }

  /**
   * Forgets what a link has named, because the person wants to sign in another way. The next
   * sign-in goes over the connection that they have used last, unless it is the same one.
   */
  forgetLink(): void {
    if (this.#memory?.read(USED) === this.#linked) {
      this.#memory?.keep(USED, undefined);
    }
    this.#named = undefined;
    this.#memory?.keep(NAMED, undefined);
  }

  /** Notes that no session has come of the sign-in. The next one goes over the same connection. */
  fail(): void {
    this.#memory?.keep(BEGUN, undefined);
  }

  /**
   * Notes that there is a session, and over which connection the person has signed in. Only K01
   * knows that: on the way there, the person may have chosen another one than the link. What the
   * link has named does not count any more.
   */
  succeed(connection: string | undefined): void {
    this.#named = undefined;
    this.#memory?.keep(USED, connection);
    this.#memory?.keep(BEGUN, undefined);
    this.#memory?.keep(NAMED, undefined);
  }

  /** The connection that a link has named, to this page or to one before it in this tab. */
  get #linked(): string | undefined {
    return this.#named ?? this.#memory?.read(NAMED);
  }
}
