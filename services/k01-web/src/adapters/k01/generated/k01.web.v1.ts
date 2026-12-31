// @generated from contracts/common.yaml contracts/k01-web.openapi.yaml by tools/contracts/generate.py
// The types of k01.web.v1, version 0.5.0.

/** What goes into every operation and what comes back. */
export interface Operations {
  /** Open the web application */
  readonly openApplication: {
    readonly input: {
      readonly [name: string]: never;
    };
    readonly answers: {
      readonly 200: string;
    };
  };

  /** Open the web application with a conversation */
  readonly openConversation: {
    readonly input: {
      readonly conversation: Id;
    };
    readonly answers: {
      readonly 200: string;
    };
  };

  /** Open the web application with the messages of the person */
  readonly openMessages: {
    readonly input: {
      readonly [name: string]: never;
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
      readonly [name: string]: never;
    };
    readonly answers: {
      readonly 204: undefined;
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

/** UUIDv7 per RFC 9562. */
export type Id = string;

export interface Session {
  /** Pseudonym of the person, so that the application can tell what is their own */
  readonly person: string;
  readonly area: Area;
  /** All areas of the person, in alphabetical order */
  readonly areas: ReadonlyArray<Area>;
  /** When the person signed in at the IDM */
  readonly signed_in: Timestamp;
  /** When the session ends if nobody uses it before */
  readonly unused_until: Timestamp;
  /** When the session ends in any case */
  readonly ends: Timestamp;
  /** Value for the header Mycelvion-CSRF */
  readonly csrf: string;
}

/** RFC 3339 in UTC with milliseconds. */
export type Timestamp = string;
