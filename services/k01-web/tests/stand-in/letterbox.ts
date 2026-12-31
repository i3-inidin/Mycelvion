// The messages for the person at the stand-in for K01. It gives them out and notes what was seen,
// as K01 does (K01 LLD 5.1).

import type { Message, MessageList } from "../../src/adapters/k01/generated/k01.api.v1.ts";

/** The messages for the person. */
export class Letterbox {
  /** The messages of the area in which the person works, and those of none, the newest first. */
  messages: Message[] = [];
  /** What waits in other areas. */
  elsewhere: NonNullable<MessageList["elsewhere"]> = [];
  /** The languages in which the application has asked for them. */
  readonly languages: (string | null)[] = [];

  /** Returns the messages that a query asks for. */
  give(query: URLSearchParams): MessageList {
    this.languages.push(query.get("language"));
    const before = this.messages.findIndex(({ id }) => id === query.get("before"));
    const limit = Number(query.get("limit") ?? 100);
    return {
      messages: this.messages.slice(before + 1, before + 1 + limit),
      ...this.count(),
    };
  }

  /** Returns how many the person has not seen. */
  count(): Pick<MessageList, "unseen" | "elsewhere"> {
    return {
      unseen: this.messages.filter(({ seen }) => !seen).length,
      ...(this.elsewhere.length > 0 && { elsewhere: this.elsewhere }),
    };
  }

  /** Notes that the person has seen some of them. */
  note({ messages }: { readonly messages: readonly string[] }): void {
    this.messages = this.messages.map((each) =>
      messages.includes(each.id) ? { ...each, seen: true } : each,
    );
  }
}
