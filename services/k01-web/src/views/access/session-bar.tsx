// The part of the header for people who are signed in.

import type { Access, AccessState } from "../../domain/access/access.ts";
import { filled } from "../../languages/languages.ts";
import { useTexts } from "../language.ts";
import { TroubleNote } from "../trouble-note.tsx";

/** What the bar needs. */
export interface SessionBarProps {
  readonly access: Access;
  readonly state: Extract<AccessState, { readonly kind: "signed_in" }>;
}

/** Says in which area the person works, if they have several, and lets them leave. */
export function SessionBar({ access, state }: SessionBarProps) {
  const texts = useTexts().access;
  const { session, stillIn } = state;
  return (
    <>
      {session.areas.length > 1 && <p>{filled(texts.area, { area: session.area })}</p>}
      <button
        type="button"
        onClick={() => {
          void access.signOut();
        }}
      >
        {texts.sign_out}
      </button>
      {stillIn !== undefined && (
        <div className="wide">
          <p>{texts.still_in}</p>
          <TroubleNote trouble={stillIn} />
        </div>
      )}
    </>
  );
}
