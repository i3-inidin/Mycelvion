// Tells people that their session is about to end, and lets them go on with it.

import { useEffect, useRef } from "react";

import type { Watch, WatchState } from "../../domain/access/watch.ts";
import { filled } from "../../languages/languages.ts";
import { useTexts } from "../language.ts";
import { timeOf } from "../times.ts";
import { TroubleNote } from "../trouble-note.tsx";

/** What the note needs. */
export interface EndingNoteProps {
  readonly state: Extract<WatchState, { readonly kind: "ending" }>;
  readonly watch: Watch;
  /** Learns where somebody comes from who goes to this note. */
  readonly onArrival: (from: Element | null) => void;
}

/** Says when the session ends and what goes with it. The person decides whether it goes on. */
export function EndingNote({ state, watch, onArrival }: EndingNoteProps) {
  const { code, access } = useTexts();
  const texts = access.ending;
  const note = useRef<HTMLElement>(null);
  useEffect(() => {
    // In a small window the note stands above everything else, and may be out of sight.
    note.current?.scrollIntoView({ block: "nearest" });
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
      <p role="status">{isGoingOn && texts.going_on}</p>
      {!isFinal && (
        <button
          aria-disabled={isGoingOn}
          className="first"
          type="button"
          onClick={() => {
            void watch.goOn();
          }}
          onFocus={(event) => {
            onArrival(event.relatedTarget);
          }}
        >
          {texts.go_on}
        </button>
      )}
    </section>
  );
}
