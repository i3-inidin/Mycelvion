// The way from one page of the application to another, without loading it anew.

import { Changing } from "../../domain/changing.ts";
import type { Places } from "../../domain/places.ts";

/** The pages of the application in this tab, also for the buttons "back" and "forward". */
export function placesOfTab(): Places {
  const open = new Changing(location.pathname);

  /** Whoever comes to another page begins at its heading, so nothing keeps the focus. */
  function arrive(): void {
    // The browser also tells when only the part behind "#" is another one.
    if (location.pathname !== open.now()) {
      if (document.activeElement instanceof HTMLElement) {
        document.activeElement.blur();
      }
      open.set(location.pathname);
    }
  }

  window.addEventListener("popstate", arrive);
  return {
    open,
    goTo(page) {
      if (page !== location.pathname) {
        history.pushState(null, "", page);
        arrive();
      }
    },
  };
}
