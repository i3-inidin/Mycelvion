// The tab of the browser in which the application is open.

import type { Tab } from "../../domain/access/access.ts";
import type { Memory } from "../../domain/access/sign-in.ts";
import type { News } from "../../domain/access/watch.ts";

/** The parameter with which K01 hands on what a link has named (contract k01.web.v1). */
const CONNECTION = "connection";

const GOING_ON: News = "going_on";

/** Leads to the other tabs of the application. Only pages of this address can use it. */
const others = new BroadcastChannel("session");

/** The tab of the browser in which the application is open. */
export const tab: Tab = {
  page: () => location.pathname,

  leaveFor(address) {
    location.assign(address);
  },

  memory: memoryOfTab(),

  takeConnection() {
    const address = new URL(location.href);
    const connection = address.searchParams.get(CONNECTION) ?? undefined;
    if (connection !== undefined) {
      address.searchParams.delete(CONNECTION);
      history.replaceState(history.state, "", address);
    }
    return connection;
  },

  tellOthers(news) {
    others.postMessage(news);
  },
};

function memoryOfTab(): Memory | undefined {
  let storage: Storage;
  try {
    storage = sessionStorage;
  } catch {
    // The browser keeps nothing for this page, not even cookies.
    return undefined;
  }
  return {
    read: (name) => storage.getItem(name) ?? undefined,
    keep(name, text) {
      try {
        if (text === undefined) {
          storage.removeItem(name);
        } else {
          storage.setItem(name, text);
        }
      } catch {
        // The storage is full or takes nothing. People can sign in all the same (Memory.keep).
      }
    },
  };
}

/** Calls a function with the news of other tabs. */
export function whenTold(work: (news: News) => void): void {
  others.addEventListener("message", ({ data }: MessageEvent<unknown>) => {
    // A tab with another version may say more than this one knows. Something has changed then.
    work(data === GOING_ON ? GOING_ON : "changed");
  });
}

/**
 * Calls a function when the person or the connection is back. A device that wakes up does not say
 * so by itself: the page may have been visible all the time.
 */
export function whenBack(work: () => void): void {
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") {
      work();
    }
  });
  for (const event of ["focus", "online", "pageshow"]) {
    window.addEventListener(event, work);
  }
}
