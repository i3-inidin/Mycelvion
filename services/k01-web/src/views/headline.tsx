// The heading of what a person sees.

import type { ReactNode } from "react";

/**
 * The heading of what a person sees. Whoever has pressed a button that is gone afterwards goes on
 * here with the keyboard or a screen reader, and not at the begin of the page.
 */
export function Headline({ children }: { readonly children: ReactNode }) {
  return (
    <h1 ref={takeOver} tabIndex={-1}>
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
function takeOver(heading: HTMLHeadingElement | null): void {
  if (heading === null) {
    return;
  }
  const isFirst = !begun.has(document);
  begun.add(document);
  if (!isFirst && document.activeElement === document.body) {
    heading.focus();
  }
}
