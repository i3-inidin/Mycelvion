// What is halted, and what a person can do about it (K14 LLD 2, and 3.2 to 3.4).

/** What people can halt. */
export type Scope =
  "installation" | "area" | "agent" | "tool" | "action_type" | "task" | "token" | "key";

/** Whether a halt stops everything that it covers, or only actions. */
export type Effect = "stop" | "read_only";

/** Why something is halted. The last three come only from the platform itself. */
export type Reason =
  | "incident"
  | "misuse"
  | "test"
  | "report"
  | "other"
  | "evidence_missing"
  | "keys_unavailable"
  | "state_lost";

/** That a person wants a halt to end. */
export interface Approval {
  /** The pseudonym of the person. */
  readonly author: string;
  readonly justification: string;
  readonly time: Date;
}

/** How far the end of a halt has come that people want. */
export interface Release {
  readonly approvals: readonly Approval[];
  /** Until when a second person can agree; undefined if nobody is missing. */
  readonly until: Date | undefined;
  /** For how long the halt will be, or was, under observation. */
  readonly minutes: number;
}

/** What another part of the platform has to do because of a halt. */
export interface FollowUp {
  /** The number of the component. */
  readonly component: string;
  /** When it has confirmed that it has done its part; undefined as long as it has not. */
  readonly done: Date | undefined;
}

/** Why a halt has come back after people had agreed that it ends. */
export interface Return {
  /** Another halt, an anomaly, or that what the platform needs was missing again. */
  readonly cause: "halt" | "anomaly" | "signal";
  /** The ID of the other halt. Whoever sees this one cannot always see that one. */
  readonly halt: string | undefined;
  /** What the anomaly was about. */
  readonly dimension: "agent" | "tool" | "action_type" | "component" | undefined;
  readonly subject: string | undefined;
}

/** A halt. All times are by the clock of this device. */
export interface Halt {
  readonly id: string;
  /**
   * Another one whenever the halt has changed its state. It says which halt a person has seen:
   * one that is under observation can come back with the same ID.
   */
  readonly revision: number;
  /** What it covers. Halts with the scope system come from the platform, and end by themselves. */
  readonly scope: Scope | "system";
  /** What exactly; undefined for the installation and the system. */
  readonly target: string | undefined;
  /** What it was ordered to stop. */
  readonly effect: Effect;
  readonly reason: Reason;
  /** What the person has written who ordered it. */
  readonly text: string | undefined;
  /** The documented review that stands in for a second person. */
  readonly review: string | undefined;
  readonly state: "pending" | "active" | "observation" | "released" | "lapsed";
  /** Who ordered it, then who confirmed it. */
  readonly authors: readonly string[];
  readonly created: Date;
  /** When it came into force the last time; undefined if it never did, or if nobody knows. */
  readonly since: Date | undefined;
  /** Why it has come back; undefined if it never did, or if nobody knows. */
  readonly returned: Return | undefined;
  /** Until when a second person can confirm it. */
  readonly confirmUntil: Date | undefined;
  readonly observationUntil: Date | undefined;
  /** When it was over. */
  readonly ended: Date | undefined;
  readonly release: Release | undefined;
  readonly followUps: readonly FollowUp[];
}

/** What a person may do with halts at the moment. */
export interface Rights {
  /** Whether that is decided. If not, nobody can end a halt, and roles from before let halt. */
  readonly isDecided: boolean;
  /** What they may halt. */
  readonly order: readonly Scope[];
  /** Of what they may end a halt. */
  readonly release: readonly Scope[];
}

/** Who wants to do something. Nobody knows the rights if K01 has not said them. */
export interface Actor {
  /** The pseudonym of the person. */
  readonly person: string;
  readonly rights: Rights | undefined;
}

/** Returns until when a second person can confirm a halt or its end, if one is missing. */
export function waitsUntil({ state, confirmUntil, release }: Halt): Date | undefined {
  switch (state) {
    case "pending":
      return confirmUntil;
    case "active":
      return release?.until;
    case "observation":
    case "released":
    case "lapsed":
      return undefined;
  }
}

/** Where a halt stands on the page until it is over, in the order in which people need them. */
export const GROUPS = ["waiting", "in_force", "observation"] as const;

/** One of the groups. What waits needs a second person in time. */
export type Group = (typeof GROUPS)[number] | "over";

/** Returns the group of a halt. */
export function groupOf(halt: Halt): Group {
  switch (halt.state) {
    case "pending":
      return "waiting";
    case "active":
      return waitsUntil(halt) === undefined ? "in_force" : "waiting";
    case "observation":
      return "observation";
    case "released":
    case "lapsed":
      return "over";
  }
}

/** Tells whether a person has already said what a halt waits for, so that somebody else has to. */
export function hasSpoken({ state, authors, release }: Halt, person: string): boolean {
  return state === "pending"
    ? authors.includes(person)
    : release?.approvals.some(({ author }) => author === person) === true;
}

/** Tells whether to offer to a person that they confirm a halt. K14 decides whether they may. */
export function canConfirm(halt: Halt, { person, rights }: Actor): boolean {
  const isAllowed = rights?.order.includes("installation") ?? true;
  return halt.state === "pending" && isAllowed && !hasSpoken(halt, person);
}

/** Tells whether to offer to a person that they end a halt. K14 decides whether they may. */
export function canRelease(halt: Halt, { person, rights }: Actor): boolean {
  const { scope, state } = halt;
  const isAllowed = scope !== "system" && (rights?.release.includes(scope) ?? true);
  return state === "active" && isAllowed && !hasSpoken(halt, person);
}
