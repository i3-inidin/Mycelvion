// The messages for the person as K01 has them (contract k01.api.v1).

import type { Part, Post } from "../../domain/messages/inbox.ts";
import type { Content, Message } from "../../domain/messages/message.ts";
import type { Api } from "./api.ts";
import { answered } from "./failures.ts";
import type { Message as Sent } from "./generated/k01.api.v1.ts";

/** How many messages come at once. */
const LIMIT = 50;

/** The messages for the person as K01 has them. */
export class K01Post implements Post {
  readonly #api: Api;
  readonly #language: string | undefined;

  /** A text comes in the given language if its workflow has it. */
  constructor(api: Api, language: string | undefined) {
    this.#api = api;
    this.#language = language;
  }

  /** Returns the newest messages, or those that follow one of them. */
  async read(before?: string): Promise<Part> {
    const input = {
      limit: LIMIT,
      ...(this.#language !== undefined && { language: this.#language }),
      ...(before !== undefined && { before }),
    };
    const { body } = await answered(this.#api.call("myMessages", input));
    return {
      messages: body.messages.map(messageOf),
      unseen: body.unseen,
      elsewhere: body.elsewhere ?? [],
      isLast: body.messages.length < LIMIT,
    };
  }

  /** Notes that the person has seen some of their messages. */
  async noteSeen(messages: readonly string[]): Promise<void> {
    await answered(this.#api.call("seenMessages", { body: { messages } }));
  }
}

/** Returns a message as the domain knows it. */
export function messageOf(sent: Sent): Message {
  const { id, time, area, workflow, seen } = sent;
  return { id, time: new Date(time), area, workflow, isSeen: seen, content: contentOf(sent) };
}

/** Returns what a message says. If a part of it is missing, the person has to learn that. */
function contentOf(sent: Sent): Content {
  const { kind, about } = sent;
  switch (kind) {
    case "message": {
      const { subject, text, language, link } = sent;
      if (subject !== undefined && text !== undefined && language !== undefined) {
        return { kind, subject, text, language, address: link, hasTask: about !== undefined };
      }
      break;
    }
    case "task":
      if (sent.title !== undefined) {
        return { kind, title: sent.title };
      }
      break;
    case "incident":
      if (sent.severity !== undefined && about !== undefined) {
        return { kind, severity: sent.severity, incident: about };
      }
      break;
    case "data_request":
      if (sent.outcome !== undefined && about !== undefined) {
        return { kind, outcome: sent.outcome, request: about };
      }
      break;
  }
  return { kind: "incomplete", about: kind };
}
