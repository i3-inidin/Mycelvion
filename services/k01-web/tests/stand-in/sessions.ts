// A stand-in for the sessions of K01 and for whoever listens to the watch, by a clock of the test.

import type { TestContext } from "node:test";
import { setImmediate } from "node:timers/promises";

import type { Glance, Session, Sessions } from "../../src/domain/access/access.ts";
import type { Standstill } from "../../src/domain/access/standstill.ts";
import { Watch } from "../../src/domain/access/watch.ts";
import { Trouble, type TroubleText } from "../../src/domain/trouble.ts";

/** Milliseconds. */
export const SECOND = 1_000;
/** Milliseconds. */
export const MINUTE = 60 * SECOND;

/** A K01 with one session. Everything that it answers follows from its times. */
export class FakeSessions implements Sessions {
  /** What the application has asked for, in its order. */
  readonly calls: string[] = [];
  /** Who is signed in. */
  person = "p-1";
  /** The area in which they work. */
  area = "estonia";
  /** The connection over which they have signed in. */
  connection: string | undefined;
  /** When the session ends if nobody uses it. */
  unusedUntil: number;
  /** When it ends in any case. */
  ends = 480 * MINUTE;
  /** What stands still. */
  halted: readonly Standstill[] = [];
  /** How many new messages wait. */
  unseen = 0;
  /** How long K01 needs to go on with a session. */
  slowness = 0;
  /** What does not work at the moment. Without a text, no answer comes at all. */
  failing: { readonly text?: TroubleText } | undefined;

  constructor(unusedUntil: number) {
    this.unusedUntil = unusedUntil;
  }

  /** The session as it is now. */
  get session(): Session {
    const at = Math.min(this.unusedUntil, this.ends);
    const end = { at: new Date(at), isFinal: at === this.ends };
    const { area, connection, halted, person } = this;
    const named = connection !== undefined && { connection };
    return { person, area, areas: ["estonia", "latvia"], ...named, halted, end };
  }

  /** Returns the session, as long as its time is not over. */
  current(): Promise<Session> {
    return this.#answer("current", () => this.session);
  }

  /** Returns the session and the number of messages. */
  glance(): Promise<Glance> {
    return this.#answer("glance", () => ({
      session: this.session,
      count: { unseen: this.unseen, elsewhere: [] },
    }));
  }

  /** Goes on with the session. The time counts from the question, however long the answer takes. */
  async goOn(): Promise<Session> {
    const asked = Date.now();
    await this.#answer("go on", () => undefined);
    if (this.slowness > 0) {
      await new Promise((resolve) => setTimeout(resolve, this.slowness));
    }
    // Whatever goes wrong meanwhile counts too, but not that the time is over.
    if (this.failing?.text !== undefined) {
      throw troubleOf(this.failing.text);
    }
    this.unusedUntil = asked + 30 * MINUTE;
    return this.session;
  }

  /** Goes to another area. */
  choose(): Promise<Session> {
    return this.#answer("choose", () => this.session);
  }

  /** Signs out. */
  end(): Promise<void> {
    return this.#answer("end", () => undefined);
  }

  /** Signs out if the time is over, which it is not as long as this K01 answers at all. */
  endIfOver(): Promise<boolean> {
    return this.#answer("end if over", () => false);
  }

  /** Only notes that it was asked for. */
  hold(): void {
    this.calls.push("hold");
  }

  /** Only notes that it was asked for. */
  forget(): void {
    this.calls.push("forget");
  }

  /** Returns where the sign-in begins. */
  signInAddress(): string {
    return "/sign-in";
  }

  #answer<T>(call: string, answer: () => T): Promise<T> {
    this.calls.push(call);
    if (this.failing !== undefined) {
      const { text } = this.failing;
      return text === undefined ? new Promise<T>(() => undefined) : Promise.reject(troubleOf(text));
    }
    if (Date.now() >= this.session.end.at.getTime()) {
      return Promise.reject(troubleOf("sign_in"));
    }
    return Promise.resolve(answer());
  }
}

/** What a test has of a watch that has begun. */
export interface Begun {
  /** What the watch has reported. */
  readonly heard: string[];
  readonly k01: FakeSessions;
  readonly watch: Watch;
}

/** Begins to watch over a session at the time 0. */
export function begin(t: TestContext, unusedUntil: number): Begun {
  t.mock.timers.enable({ apis: ["setTimeout", "Date"], now: 0 });
  const heard: string[] = [];
  const k01 = new FakeSessions(unusedUntil);
  const watch = new Watch(k01, {
    over: () => heard.push("over"),
    changed: () => heard.push("changed"),
    signedInOver: (connection) => heard.push(`signed in over ${connection ?? "no name"}`),
    tell: (news) => heard.push(`tells ${news}`),
  });
  watch.begin(k01.session);
  return { heard, k01, watch };
}

/** Lets time pass, second by second, so that every answer comes in its time. */
export async function pass(t: TestContext, milliseconds: number): Promise<void> {
  for (let gone = 0; gone < milliseconds; gone += SECOND) {
    t.mock.timers.tick(SECOND);
    await setImmediate();
  }
}

/** Returns the trouble with a text. */
export function troubleOf(text: TroubleText): Trouble {
  return new Trouble(text, "run-1", new Error("refused"));
}
