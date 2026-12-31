// The tab of the browser in which the application is open.

import type { Tab } from "../../domain/access/access.ts";

const SIGN_IN = "sign-in";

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

  tellOthers() {
    // The others ask K01 themselves how it stands, so nobody has to believe this.
    others.postMessage("changed");
  },
};

/** Calls a function when the person is back at this tab, and when another tab has news. */
export function whenBack(work: () => void): void {
  others.addEventListener("message", work);
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") {
      work();
    }
  });
}
