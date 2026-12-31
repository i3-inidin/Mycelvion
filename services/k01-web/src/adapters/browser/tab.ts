// The tab of the browser in which the application is open.

import type { Tab } from "../../domain/access/access.ts";
import type { News } from "../../domain/access/watch.ts";

const SIGN_IN = "sign-in";

const GOING_ON: News = "going_on";

/** Leads to the other tabs of the application. Only pages of this address can use it. */
const others = new BroadcastChannel("session");

/** The tab of the browser in which the application is open. */
export const tab: Tab = {
  page: () => location.pathname,

  leaveFor(address) {
    location.assign(address);
  },

  hasBegunSignIn() {
    try {
      return sessionStorage.getItem(SIGN_IN) !== null;
    } catch {
      // The browser keeps nothing for this page, not even cookies, so no sign-in can lead anywhere.
      return true;
    }
  },

  keepSignIn(begun) {
    try {
      if (begun) {
        sessionStorage.setItem(SIGN_IN, "begun");
      } else {
        sessionStorage.removeItem(SIGN_IN);
      }
    } catch {
      // hasBegunSignIn finds out about this by itself.
    }
  },

  tellOthers(news) {
    others.postMessage(news);
  },
};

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
