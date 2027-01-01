// A stand-in for a tab of the browser, and for a K01 that refuses what a test wants.

import type { TestContext } from "node:test";

import { Access, type Session, type Sessions, type Tab } from "../../src/domain/access/access.ts";
import type { Memory } from "../../src/domain/access/sign-in.ts";
import type { News } from "../../src/domain/access/watch.ts";
import { Trouble, type TroubleText } from "../../src/domain/trouble.ts";

/** The session of everybody here. */
export const SESSION: Session = {
  person: "p-1",
  area: "estonia",
  areas: ["estonia", "latvia"],
  halted: [],
  end: { at: new Date(Date.now() + 1_800_000), isFinal: false },
};
/** Where the sign-in begins from the page that is open. */
export const SIGN_IN = "/sign-in?return_to=/conversations/1";

/** What K01 refuses at the moment, by the text that the person reads, and what else it says. */
export interface Refusals {
  current?: TroubleText;
  glance?: TroubleText;
  end?: TroubleText;
  choose?: TroubleText;
  /** Whether the session goes on for K01, so that a page that takes it for over ends nothing. */
  goesOn?: boolean;
  /** The connection of the session, which K01 names if there is one. */
  connection?: string;
}

/** A tab that only keeps what the application does with it. */
export class FakeTab implements Tab {
  /** The addresses for which the application has left the page. */
  readonly visited: string[] = [];
  /** What the other tabs were told. */
  readonly told: News[] = [];
  /** What the tab keeps, also when another page is open in it. */
  readonly kept: Map<string, string>;
  /** What the application uses to keep it. */
  readonly memory: Memory;
  readonly #link: string | undefined;

  constructor(kept = new Map<string, string>(), link?: string) {
    this.kept = kept;
    this.#link = link;
    this.memory = {
      read: (name) => kept.get(name),
      keep(name, text) {
        if (text === undefined) {
          kept.delete(name);
        } else {
          kept.set(name, text);
        }
      },
    };
  }

  /** Returns the page that is open. */
  page(): string {
    return "/conversations/1";
  }

  /** Notes the address and stays. */
  leaveFor(address: string): void {
    this.visited.push(address);
  }

  /** Returns the connection that a link has named. */
  takeConnection(): string | undefined {
    return this.#link;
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

/** Opens the application, in a tab of its own if there is none already. */
export function open(t: TestContext, refusals: Refusals, tab = new FakeTab()): Opened {
  const { connection: named } = refusals;
  const session: Session = { ...SESSION, ...(named !== undefined && { connection: named }) };
  const sessions: Sessions = {
    current: () => outcome(refusals.current, session),
    glance: () => outcome(refusals.glance, { session, count: { unseen: 0, elsewhere: [] } }),
    goOn: () => outcome(undefined, session),
    choose: (area) => outcome(refusals.choose, { ...session, area }),
    end: () => outcome(refusals.end, undefined),
    endIfOver: () => outcome(refusals.end, refusals.goesOn !== true),
    hold: () => undefined,
    forget: () => undefined,
    signInAddress: (page, connection) =>
      `/sign-in?return_to=${page}${connection === undefined ? "" : `&connection=${connection}`}`,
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
