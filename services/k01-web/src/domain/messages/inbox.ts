// The messages of the person who is signed in, and what they do with them (K01 LLD 5.1).

import { Changing } from "../changing.ts";
import { type Trouble, troubleIn } from "../trouble.ts";
import { canBeSeen, type Message } from "./message.ts";

/** The most messages of which K01 takes in one call that they were seen. */
const MOST_SEEN = 200;

/** Another area of the person in which something waits. */
export interface Elsewhere {
  readonly area: string;
  /** How many messages the person has not seen there. */
  readonly unseen: number;
}

/** How many messages the person has not seen, as K01 has counted them. */
export interface Count {
  /** Those in this area and in none. */
  readonly unseen: number;
  readonly elsewhere: readonly Elsewhere[];
}

/** A part of the messages, the newest first. */
export interface Part extends Count {
  readonly messages: readonly Message[];
  /** Whether there are no older ones. */
  readonly isLast: boolean;
}

/** What K01 does for this part. Whatever does not work is a Trouble. */
export interface Post {
  /** Returns the newest messages, or those that follow one of them. */
  read(before?: string): Promise<Part>;
  /** Notes that the person has seen some of their messages. */
  noteSeen(messages: readonly string[]): Promise<void>;
}

/** What the person wants with the messages that are there: older ones, or to have seen some. */
export type Wish =
  { readonly kind: "older" } | { readonly kind: "seen"; readonly messages: readonly string[] };

/** What there is to show. That messages could not be read is something else than none at all. */
export type InboxState =
  | { readonly kind: "looking" }
  | { readonly kind: "failed"; readonly trouble: Trouble }
  | {
      readonly kind: "there";
      readonly part: Part;
      /** What the person has just wanted and is not done yet. */
      readonly open?: Wish;
      /** What the person has wanted and did not work. */
      readonly failed?: { readonly wish: Wish; readonly trouble: Trouble };
    };

/** What is known about the number of messages. It can be newer than the messages that are there. */
export type CountState =
  | { readonly kind: "looking" }
  | { readonly kind: "failed" }
  | {
      readonly kind: "there";
      readonly count: Count;
      readonly asOf: Date;
      /** Whether the application has tried since then and could not find out more. */
      readonly isOld: boolean;
    };

/** The messages of the person who is signed in. */
export class Inbox {
  /** What there is to show now. */
  readonly state = new Changing<InboxState>({ kind: "looking" });
  /** How many wait for the person. */
  readonly count = new Changing<CountState>({ kind: "looking" });
  readonly #post: Post;
  #isBusy = false;

  constructor(post: Post) {
    this.#post = post;
  }

  /** Asks for the messages anew, unless something else is under way. */
  async look(): Promise<void> {
    await this.#alone(async () => {
      this.state.set({ kind: "looking" });
      try {
        const part = await this.#post.read();
        this.state.set({ kind: "there", part });
        this.#counted(part);
      } catch (thrown) {
        this.state.set({ kind: "failed", trouble: troubleIn(thrown) });
        this.#notCounted();
      }
    });
  }

  /**
   * Notes what a look in between has found out: how many messages wait, or nothing because it did
   * not work. What the application has learned after it had asked counts more.
   */
  hear(count: Count | undefined, asked: Date): void {
    const known = this.count.now();
    if (known.kind === "there" && known.asOf > asked) {
      return;
    }
    if (count === undefined) {
      this.#notCounted();
    } else {
      this.#counted(count, asked);
    }
  }

  /** Asks for the messages that are older than those that are there. */
  async lookFurther(): Promise<void> {
    await this.#wish({ kind: "older" }, async (part) => {
      const further = await this.#post.read(part.messages.at(-1)?.id);
      const messages = [...part.messages, ...further.messages];
      // The numbers go with the newest messages, and those are as they were.
      this.#show({ ...part, messages, isLast: further.isLast });
      this.#counted(further);
    });
  }

  /**
   * Notes that the person has seen some of the messages. They are seen only when K01 has noted it;
   * if that does not work, they stay as they are.
   */
  async see(messages: readonly Message[]): Promise<void> {
    const wanted = messages.filter(canBeSeen).map(({ id }) => id);
    const wish: Wish = { kind: "seen", messages: wanted };
    await this.#wish(wish, async (part) => {
      let now = part;
      for (let start = 0; start < wanted.length; start += MOST_SEEN) {
        const some = wanted.slice(start, start + MOST_SEEN);
        const asked = new Date();
        await this.#post.noteSeen(some);
        now = withSeen(now, some);
        this.#show(now, wish);
        const known = this.count.now();
        if (known.kind !== "there") {
          this.#counted(without(part, some.length));
        } else if (known.asOf <= asked) {
          this.#counted(without(known.count, some.length));
        }
        // K01 has counted later than that, so these messages are not among the new ones any more.
      }
      this.#show(now);
    });
  }

  /** Does what the person wants with the messages that are there. If it fails, they stay. */
  async #wish(wish: Wish, work: (part: Part) => Promise<void>): Promise<void> {
    await this.#alone(async () => {
      const before = this.state.now();
      if (before.kind !== "there") {
        return;
      }
      this.#show(before.part, wish);
      try {
        await work(before.part);
      } catch (thrown) {
        const failed = { wish, trouble: troubleIn(thrown) };
        const state = this.state.now();
        const { part } = state.kind === "there" ? state : before;
        this.state.set({ kind: "there", part, failed });
      }
    });
  }

  #show(part: Part, open?: Wish): void {
    this.state.set({ kind: "there", part, ...(open !== undefined && { open }) });
  }

  #counted({ unseen, elsewhere }: Count, asOf = new Date()): void {
    this.count.set({ kind: "there", count: { unseen, elsewhere }, asOf, isOld: false });
  }

  /** What was known stays, but it is out of date. Nothing known is something else than none. */
  #notCounted(): void {
    const known = this.count.now();
    this.count.set(known.kind === "there" ? { ...known, isOld: true } : { kind: "failed" });
  }

  /** Does one thing after the other: what comes meanwhile is left out. */
  async #alone(work: () => Promise<void>): Promise<void> {
    if (this.#isBusy) {
      return;
    }
    this.#isBusy = true;
    try {
      await work();
    } finally {
      this.#isBusy = false;
    }
  }
}

/** Returns a part after K01 has noted that some of its messages were seen. */
function withSeen(part: Part, seen: readonly string[]): Part {
  const messages = part.messages.map((each) =>
    seen.includes(each.id) ? { ...each, isSeen: true } : each,
  );
  return { ...without(part, seen.length), messages };
}

/** Returns the same after the person has seen some messages more. */
function without<T extends Count>(count: T, seen: number): T {
  return { ...count, unseen: Math.max(0, count.unseen - seen) };
}
