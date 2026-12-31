// What a tab remembers about signing in while the application is not open (K01 LLD part 4, 2).

/** Keeps texts for one tab, also while another page is open in it. */
export interface Memory {
  read(name: string): string | undefined;
  /** Keeps a text, or forgets it if there is none any more. */
  keep(name: string, text: string | undefined): void;
}

/** The connection of a sign-in that has begun and of which no session has come so far. */
const BEGUN = "sign-in";
/** The connection that a link has named. It counts until there is a session. */
const NAMED = "connection-of-link";
/** The connection over which the person has signed in last. */
const USED = "connection";
/** Stands for the connection that K02 takes if nobody names one. */
const FIRST = "";

/** The sign-ins of one tab, and over which connection to an IDM they go. */
export class SignIn {
  readonly #memory: Memory | undefined;

  /** Without a memory the browser keeps no cookies either, so no sign-in can lead anywhere. */
  constructor(memory: Memory | undefined, named: string | undefined) {
    this.#memory = memory;
    if (named !== undefined) {
      memory?.keep(NAMED, named);
    }
  }

  /** Whether a sign-in has begun in this tab and no session has come of it so far. */
  get hasBegun(): boolean {
    return this.#memory === undefined || this.#memory.read(BEGUN) !== undefined;
  }

  /** Begins a sign-in, and returns its connection. The first one has no name. */
  begin(): string | undefined {
    const connection = this.#memory?.read(NAMED) ?? this.#memory?.read(USED);
    this.#memory?.keep(BEGUN, connection ?? FIRST);
    return connection;
  }

  /** Notes that no session has come of the sign-in. The next one goes over the same connection. */
  fail(): void {
    this.#memory?.keep(BEGUN, undefined);
  }

  /**
   * Notes that there is a session. What a link has named does not count any more: only a connection
   * over which the person has really signed in here leads them back there later.
   */
  succeed(): void {
    const begun = this.#memory?.read(BEGUN);
    if (begun !== undefined) {
      this.#memory?.keep(USED, begun === FIRST ? undefined : begun);
    }
    this.#memory?.keep(BEGUN, undefined);
    this.#memory?.keep(NAMED, undefined);
  }
}
