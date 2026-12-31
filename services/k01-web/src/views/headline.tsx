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

/** Gives the focus to a heading if a person has lost it. */
function takeOver(heading: HTMLHeadingElement | null): void {
  const isLost = document.activeElement === document.body;
  if (isLost && navigator.userActivation.hasBeenActive) {
    heading?.focus();
  }
}
