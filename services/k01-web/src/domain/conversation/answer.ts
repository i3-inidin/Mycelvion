// What comes of a question (K05 LLD 2).

/** How far a person can rely on something, the strongest first (K05 LLD 2.4). */
export type Status = "authoritative" | "reviewed" | "proven" | "proposal";

/** A passage that the person may read, and on which a part of an answer rests. */
export interface Source {
  /** The same passage has the same ID everywhere. */
  readonly passage: string;
  readonly status: Status;
  /** Undefined if the original has none. */
  readonly title: string | undefined;
  /** Where the original is. A source can name anything here, so canBeOpened comes first. */
  readonly address: string | undefined;
  /** The passage or its begin; a conversation keeps no text of sources. */
  readonly quote: string | undefined;
  /** When the original was last changed. */
  readonly modified: Date | undefined;
  /** When its validity ends; this can be over. */
  readonly validUntil: Date | undefined;
}

/** One part of an answer, which the assistant has checked against its sources. */
export interface Claim {
  readonly text: string;
  readonly sources: readonly Source[];
}

/** Why the assistant does not answer a question (K05 LLD 2.5). */
export type Abstention =
  | "no_question"
  | "no_evidence"
  | "insufficient"
  | "contradictory"
  | "outdated"
  | "not_allowed_model";

/** What was missing, so that the assistant could not find out. */
export type Missing = "knowledge" | "model" | "budget";

/** How a question has ended. */
export type Outcome =
  | {
      readonly kind: "answered";
      readonly claims: readonly Claim[];
      /** The weakest status among all sources; undefined if no part is left. */
      readonly status: Status | undefined;
      /** Sources that say something else but count less. */
      readonly differing: readonly Source[];
      /** How many parts were taken out later, because their source is gone or not valid. */
      readonly removed: number;
      /** How many parts are held back, because nobody can check their source at the moment. */
      readonly withheld: number;
    }
  | {
      readonly kind: "abstained";
      readonly reason: Abstention;
      /** Sources that contradict each other, if this is the reason. */
      readonly conflicting: readonly Source[];
    }
  | { readonly kind: "unavailable"; readonly missing: Missing };

/** Something that the person wants to be remembered, and what came of it (K05 LLD 4). */
export type Remembered =
  | {
      readonly state: "stored" | "full" | "failed" | "not_here";
      /** The words of the person. */
      readonly text: string;
    }
  /** The assistant cannot tell which words the person means. */
  | { readonly state: "unclear" };

/** A question together with what came of it. */
export interface Answer {
  readonly id: string;
  readonly question: string;
  readonly outcome: Outcome;
  /** How many contradicting sources were taken out later, because they are gone or not valid. */
  readonly removedContradictions: number;
  /** How many contradicting sources are held back, because nobody can check them at the moment. */
  readonly withheldContradictions: number;
  /** Kinds of sources that did not respond: undefined if all did, empty if nobody says which. */
  readonly silent: readonly string[] | undefined;
  /** What the person's own memory did for the form of the answer; undefined if it had no part. */
  readonly memory: "applied" | "none" | "unavailable" | undefined;
  readonly remembered: readonly Remembered[];
  /** The number of the entry in the evidence chain that proves the answer. */
  readonly evidence: number;
}

/** Returns the sources of an answer, each once. A part names them by their places in this list. */
export function sourcesOf(claims: readonly Claim[]): readonly Source[] {
  const all = claims.flatMap(({ sources }) => sources);
  return [...new Map(all.map((source) => [source.passage, source])).values()];
}
