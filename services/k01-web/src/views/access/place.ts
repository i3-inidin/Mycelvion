// The place on the page at which a person is, while the end of their session comes in between.

import { useEffect, useRef } from "react";

import type { Watch, WatchState } from "../../domain/access/watch.ts";
import { takeOver } from "../focus.ts";

/**
 * Leads people back to where they were when the page can be seen again, or when the note about the
 * end is gone. A browser takes the focus away from what is hidden, and gives it back to nothing.
 * The returned function keeps where somebody comes from who goes to the note.
 */
export function usePlace(watch: Watch, kind: WatchState["kind"]): (from: Element | null) => void {
  const place = useRef<Element | null>(null);
  useEffect(
    () =>
      watch.state.follow(() => {
        // The page is still as it was: React draws it anew only after this.
        const { activeElement, body } = document;
        if (watch.state.now().kind !== "checking") {
          return;
        }
        if (activeElement === body) {
          place.current = null;
        } else if (activeElement?.closest("header, main") !== null) {
          place.current = activeElement;
        }
        // Otherwise they are at the note, and the place from which they have come is kept already.
      }),
    [watch],
  );
  useEffect(() => {
    if (kind !== "checking") {
      goBackTo(place.current);
      place.current = null;
    }
  }, [kind]);
  return (from) => {
    place.current = from;
  };
}

/** Gives the focus back. If the place is gone, the person goes on at the heading of the page. */
function goBackTo(place: Element | null): void {
  if (place instanceof HTMLElement) {
    takeOver(place.isConnected ? place : openHeading(), { preventScroll: true });
  }
}

function openHeading(): HTMLElement | null {
  const headings = [...document.querySelectorAll("h1")];
  return headings.find((each) => each.checkVisibility()) ?? null;
}
