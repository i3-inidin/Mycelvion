// The heading of what a person sees.

import type { ReactNode } from "react";

import { takeOver } from "./focus.ts";

/** The heading of what a person sees. Whoever has lost the focus goes on here. */
export function Headline({ children }: { readonly children: ReactNode }) {
  return (
    <h1 ref={takeOverHere} tabIndex={-1}>
      {children}
    </h1>
  );
}

/** Pages that have shown a heading already. */
const begun = new WeakSet<Document>();

/**
 * Gives the focus to a heading if a person has lost it. With the first heading of a page nobody has
 * lost anything: they start at the top of the page. The browser's own word on whether somebody has
 * pressed something does not say that, because it can come along from the page before.
 */
function takeOverHere(heading: HTMLHeadingElement | null): void {
  // A page that is there but not open does not count.
  if (heading === null || !heading.checkVisibility()) {
    return;
  }
  const isFirst = !begun.has(document);
  begun.add(document);
  if (!isFirst) {
    takeOver(heading);
  }
}
