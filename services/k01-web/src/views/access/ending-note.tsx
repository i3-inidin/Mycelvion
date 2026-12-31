// Tells people that their session is about to end, and lets them go on with it.

import { useEffect, useRef } from "react";

import type { Watch, WatchState } from "../../domain/access/watch.ts";
import { filled } from "../../languages/languages.ts";
import { takeOver } from "../focus.ts";
import { useTexts } from "../language.ts";
import { timeOf } from "../times.ts";
import { TroubleNote } from "../trouble-note.tsx";

/** What the note needs. */
export interface EndingNoteProps {
  readonly state: Extract<WatchState, { readonly kind: "ending" }>;
  readonly watch: Watch;
}

/** Says when the session ends and what goes with it. The person decides whether it goes on. */
export function EndingNote({ state, watch }: EndingNoteProps) {
  const { code, access } = useTexts();
  const texts = access.ending;
  const note = useRef<HTMLElement>(null);
  const former = useRef<Element | null>(null);
  useEffect(() => {
    // In a small window the note stands above everything else, and may be out of sight.
    note.current?.scrollIntoView({ block: "nearest" });
    return () => {
      // The button is gone, so the person goes on where they were before.
      if (former.current instanceof HTMLElement) {
        takeOver(former.current, { preventScroll: true });
      }
    };
  }, []);
  const { at, isFinal, isGoingOn, trouble } = state;
  const time = timeOf(at, code);
  return (
    <section aria-label={texts.label} className="ending" ref={note}>
      <div role="alert">
        <p>
          <strong>{filled(texts.text, { time })}</strong> {isFinal ? texts.final : texts.unused}
        </p>
        <p>{texts.gone}</p>
      </div>
      {trouble !== undefined && <TroubleNote trouble={trouble} />}
      {!isFinal && (
        <button
          aria-disabled={isGoingOn}
          className="first"
          type="button"
          onClick={() => {
            void watch.goOn();
          }}
          onFocus={(event) => {
            former.current = event.relatedTarget;
          }}
        >
          {texts.go_on}
        </button>
      )}
    </section>
  );
}
