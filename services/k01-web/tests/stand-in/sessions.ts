// A stand-in for the sessions of K01 and for whoever listens to the watch, by a clock of the test.

import type { TestContext } from "node:test";
import { setImmediate } from "node:timers/promises";

import type { Glance, Session, Sessions } from "../../src/domain/access/access.ts";
import { Watch } from "../../src/domain/access/watch.ts";
import { Trouble, type TroubleText } from "../../src/domain/trouble.ts";

/** Milliseconds. */
export const SECOND = 1_000;
/** Milliseconds. */
export const MINUTE = 60 * SECOND;

/** A K01 with one session. Everything that it answers follows from its times. */
export class FakeSessions implements Sessions {
  readonly calls: string[] = [];
  person = "p-1";
  unusedUntil: number;
  ends = 480 * MINUTE;
  unseen = 0;
  /** How long K01 needs to go on with a session. */
  slowness = 0;
  /** What does not work at the moment. Without a text, no answer comes at all. */
  failing: { readonly text?: TroubleText } | undefined;

  constructor(unusedUntil: number) {
    this.unusedUntil = unusedUntil;
  }

  get session(): Session {
    const at = Math.min(this.unusedUntil, this.ends);
    const end = { at: new Date(at), isFinal: at === this.ends };
    return { person: this.person, area: "estonia", areas: ["estonia"], end };
  }

  current(): Promise<Session> {
    return this.#answer("current", () => this.session);
  }

  glance(): Promise<Glance> {
    return this.#answer("glance", () => ({
      session: this.session,
      count: { unseen: this.unseen, elsewhere: [] },
    }));
  }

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

  choose(): Promise<Session> {
    return this.#answer("choose", () => this.session);
  }

  end(): Promise<void> {
    return this.#answer("end", () => undefined);
  }

  hold(): void {
    this.calls.push("hold");
  }

  forget(): void {
    this.calls.push("forget");
  }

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
