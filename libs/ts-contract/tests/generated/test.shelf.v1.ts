// @generated from tests/shelf.openapi.yaml by tools/contracts/generate.py
// The types of test.shelf.v1, version 0.1.0.

/** What goes into every operation and what comes back. */
export interface Operations {
  /** List the things on a shelf */
  readonly listThings: {
    readonly input: {
      readonly shelf: string;
      readonly limit?: number;
      readonly old?: boolean;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<Thing>;
    };
  };

  /** Put a thing on a shelf, now or as soon as there is room */
  readonly addThing: {
    readonly input: {
      readonly shelf: string;
      readonly "Idempotency-Key": string;
      readonly body: Thing;
    };
    readonly answers: {
      readonly 201: Thing;
      readonly 202: undefined;
    };
  };

  /** See what is added until the shelf is full */
  readonly watchShelf: {
    readonly input: {
      readonly shelf: string;
    };
    readonly answers: {
      readonly 200: Thing;
    };
    readonly events: {
      readonly added: Thing;
      readonly done: {
        readonly things: number;
      };
      readonly error: Problem;
    };
  };

  /** Read the label */
  readonly label: {
    readonly input: {
      readonly [name: string]: never;
    };
    readonly answers: {
      readonly 200: string;
    };
  };
}

export interface Problem {
  readonly code: string;
}

/** Something that stands on a shelf. */
export interface Thing {
  readonly id: string;
  /** What the thing consists of */
  readonly parts?: ReadonlyArray<Thing>;
}
