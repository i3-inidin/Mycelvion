// The tab of the browser in which the application is open.

import type { Tab } from "../../domain/access/access.ts";

const SIGN_IN = "sign-in";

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
};
