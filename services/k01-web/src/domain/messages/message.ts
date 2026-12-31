// What the platform tells a person (K01 LLD 5.1).

/** What a message is about: a text of a workflow, a task, an incident, or the own data. */
export type MessageKind = "message" | "task" | "incident" | "data_request";

/** How severe an incident is. */
export type Severity = "low" | "medium" | "high" | "critical";

/** What a message says. Only the first two bring words of others. */
export type Content =
  | {
      readonly kind: "message";
      readonly subject: string;
      readonly text: string;
      /** The language of subject and text. */
      readonly language: string;
      /** A workflow can name anything here, so canBeOpened comes first. */
      readonly address: string | undefined;
      /** Whether the person has a task because of it. */
      readonly hasTask: boolean;
    }
  | {
      readonly kind: "task";
      /** What the person has to do. */
      readonly title: string;
    }
  | {
      readonly kind: "incident";
      readonly severity: Severity;
      readonly incident: string;
    }
  | {
      readonly kind: "data_request";
      readonly outcome: "completed" | "rejected";
      readonly request: string;
    }
  /** A part of the message has not come. Nobody can say that they have seen it. */
  | { readonly kind: "incomplete"; readonly about: MessageKind };

/** Something that the platform tells the person. */
export interface Message {
  readonly id: string;
  /** Since when it is there. */
  readonly time: Date;
  /** The area to which it belongs; undefined if it belongs to none. */
  readonly area: string | undefined;
  /** The workflow that sends it; undefined if the platform itself does. */
  readonly workflow: string | undefined;
  /** Whether the person has said that they have seen it. */
  readonly isSeen: boolean;
  readonly content: Content;
}

/** Tells whether the person can say of a message that they have seen it. */
export function canBeSeen({ isSeen, content }: Message): boolean {
  return !isSeen && content.kind !== "incomplete";
}
