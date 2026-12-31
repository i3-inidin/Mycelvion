// A stand-in for a tab of the browser, and for a K01 that refuses what a test wants.

import type { TestContext } from "node:test";

import { Access, type Session, type Sessions, type Tab } from "../../src/domain/access/access.ts";
import type { News } from "../../src/domain/access/watch.ts";
import { Trouble, type TroubleText } from "../../src/domain/trouble.ts";

/** The session of everybody here. */
export const SESSION: Session = {
  person: "p-1",
  area: "estonia",
  areas: ["estonia", "latvia"],
  end: { at: new Date(Date.now() + 1_800_000), isFinal: false },
};
/** Where the sign-in begins from the page that is open. */
export const SIGN_IN = "/sign-in?return_to=/conversations/1";

/** What K01 refuses at the moment, by the text that the person reads. */
export interface Refusals {
  current?: TroubleText;
  glance?: TroubleText;
  end?: TroubleText;
  choose?: TroubleText;
  /** Whether the session goes on for K01, so that a page that takes it for over ends nothing. */
  goesOn?: boolean;
}

/** A tab that only keeps what the application does with it. */
export class FakeTab implements Tab {
  /** The addresses for which the application has left the page. */
  readonly visited: string[] = [];
  /** What the other tabs were told. */
  readonly told: News[] = [];
  #begun = false;

  /** Returns the page that is open. */
  page(): string {
    return "/conversations/1";
  }

  /** Notes the address and stays. */
  leaveFor(address: string): void {
    this.visited.push(address);
  }

  /** Tells whether this tab has begun a sign-in. */
  hasBegunSignIn(): boolean {
    return this.#begun;
  }

  /** Keeps whether it has. */
  keepSignIn(begun: boolean): void {
    this.#begun = begun;
  }

  /** Notes the news. */
  tellOthers(news: News): void {
    this.told.push(news);
  }
}

/** What a test has of an open application. */
export interface Opened {
  readonly access: Access;
  readonly sessions: Sessions;
  readonly tab: FakeTab;
}

/** Opens the application in a tab of its own. */
export function open(t: TestContext, refusals: Refusals): Opened {
  const tab = new FakeTab();
  const sessions: Sessions = {
    current: () => outcome(refusals.current, SESSION),
    glance: () =>
      outcome(refusals.glance, { session: SESSION, count: { unseen: 0, elsewhere: [] } }),
    goOn: () => outcome(undefined, SESSION),
    choose: (area) => outcome(refusals.choose, { ...SESSION, area }),
    end: () => outcome(refusals.end, undefined),
    endIfOver: () => outcome(refusals.end, refusals.goesOn !== true),
    hold: () => undefined,
    forget: () => undefined,
    signInAddress: (page: string) => `/sign-in?return_to=${page}`,
  };
  const access = new Access(sessions, tab);
  t.after(() => {
    access.watch.stop();
  });
  return { access, sessions, tab };
}

/** Returns a result, or the trouble that K01 makes instead. */
function outcome<T>(refusal: TroubleText | undefined, result: T): Promise<T> {
  return refusal === undefined
    ? Promise.resolve(result)
    : Promise.reject(new Trouble(refusal, "run-1", new Error("refused")));
}
