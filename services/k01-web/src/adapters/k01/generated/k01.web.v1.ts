// @generated from contracts/common.yaml contracts/k01-web.openapi.yaml by tools/contracts/generate.py
// The types of k01.web.v1, version 0.15.0.

/** What goes into every operation and what comes back. */
export interface Operations {
  /** Open the web application */
  readonly openApplication: {
    readonly input: {
      readonly connection?: string;
    };
    readonly answers: {
      readonly 200: string;
    };
  };

  /** Open the web application with a conversation */
  readonly openConversation: {
    readonly input: {
      readonly conversation: Id;
      readonly connection?: string;
    };
    readonly answers: {
      readonly 200: string;
    };
  };

  /** Open the web application with the messages of the person */
  readonly openMessages: {
    readonly input: {
      readonly connection?: string;
    };
    readonly answers: {
      readonly 200: string;
    };
  };

  /** Open the web application with what is halted */
  readonly openHalts: {
    readonly input: {
      readonly connection?: string;
    };
    readonly answers: {
      readonly 200: string;
    };
  };

  /** A file of the web application */
  readonly getAsset: {
    readonly input: {
      readonly file: string;
    };
    readonly answers: {
      readonly 200: string;
    };
  };

  /** Begin a sign-in; redirects the browser to the customer's IDM over K02 */
  readonly signIn: {
    readonly input: {
      readonly return_to?: string;
      readonly fresh?: boolean;
      readonly connection?: string;
    };
    readonly answers: {
      readonly 303: undefined;
    };
  };

  /** Return of the browser from K02; begins the session */
  readonly signedIn: {
    readonly input: {
      readonly state: string;
      readonly iss: string;
      readonly code?: string;
      readonly error?: string;
      readonly error_class?: string;
    };
    readonly answers: {
      readonly 303: undefined;
    };
  };

  /** What the application may know about the session */
  readonly getSession: {
    readonly input: {
      readonly [name: string]: never;
    };
    readonly answers: {
      readonly 200: Session;
    };
  };

  /** Sign out */
  readonly signOut: {
    readonly input: {
      readonly only_if_over?: boolean;
    };
    readonly answers: {
      readonly 204: undefined;
    };
  };

  /** Look at the session in between without using it */
  readonly glanceAtSession: {
    readonly input: {
      readonly [name: string]: never;
    };
    readonly answers: {
      readonly 200: Glance;
    };
  };

  /** Go on with the session */
  readonly continueSession: {
    readonly input: {
      readonly [name: string]: never;
    };
    readonly answers: {
      readonly 200: Session;
    };
  };

  /** Go on in another area */
  readonly chooseArea: {
    readonly input: {
      readonly body: {
        readonly area: Area;
      };
    };
    readonly answers: {
      readonly 200: Session;
    };
  };
}

/** ID of an area within the installation (I-15). */
export type Area = string;

export interface Glance {
  readonly session: Session;
  /**
   * How many messages the person has not seen, counted as in myMessages of k01.api.v1. Nothing here
   * says what they are, and none of them counts as delivered.
   */
  readonly messages: {
    /** In the area in which the person works, and in none */
    readonly unseen: number;
    /** In other areas of the person; only those in which something waits */
    readonly elsewhere?: ReadonlyArray<{
      readonly area: Area;
      readonly unseen: number;
    }>;
  };
}

/** UUIDv7 per RFC 9562. */
export type Id = string;

export interface Session {
  /** Pseudonym of the person, so that the application can tell what is their own */
  readonly person: string;
  readonly area: Area;
  /** All areas of the person, in alphabetical order */
  readonly areas: ReadonlyArray<Area>;
  /**
   * Connection to the IDM over which the person signed in, for their next sign-in. It is not there
   * if the sign-in named none, so that K02 took its first one, nor in a session that a version of
   * K01 before k01.web.v1 0.11 began
   */
  readonly connection?: string;
  /** When the person signed in at the IDM */
  readonly signed_in: Timestamp;
  /**
   * When the session ends if nobody uses it before. K02 says how long it waits, and counts from the
   * last token that K01 has asked for. K01 asks for a new one when somebody uses the session and
   * more than a tenth of that time has gone, so a use can leave this as it is. It is the same as
   * ends when the session cannot go on for longer.
   */
  readonly unused_until: Timestamp;
  /** When the session ends in any case */
  readonly ends: Timestamp;
  /**
   * The time of this answer by the clock of K01, to which the other times belong. The clock of the
   * browser can be wrong.
   */
  readonly now: Timestamp;
  /**
   * What stands still for the person at the moment, so that the application can say how far it
   * reaches; empty when nothing does. It says neither who has ordered a halt nor why: listHalts of
   * k01.api.v1 does, for those who may order or release it. Halts of single agents, tools and other
   * parts are not here; whoever uses one learns it then.
   */
  readonly halted: ReadonlyArray<Standstill>;
  /** Value for the header Mycelvion-CSRF */
  readonly csrf: string;
}

export interface Standstill {
  /**
   * installation: everything. area: one of the areas of the person, perhaps not the one in which
   * they are. unknown: K01 does not know what is halted, and treats everything as halted.
   */
  readonly scope: "installation" | "area" | "unknown";
  /** Only with the scope area */
  readonly area?: Area;
  /**
   * stop: everything there. read_only: only actions, and what takes part in them; reading and
   * asking go on.
   */
  readonly effect: "stop" | "read_only";
  /** When it was ordered; not with the scope unknown */
  readonly since?: Timestamp;
}

/** RFC 3339 in UTC with milliseconds. */
export type Timestamp = string;
