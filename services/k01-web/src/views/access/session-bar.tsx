// The part of the header for people who are signed in.

import type { Access, AccessState } from "../../domain/access/access.ts";
import { useTexts } from "../language.ts";
import { TroubleNote } from "../trouble-note.tsx";
import { useChanging } from "../use-changing.ts";
import type { Opening } from "./area-way.tsx";
import { Areas } from "./areas.tsx";

/** What the bar needs. */
export interface SessionBarProps {
  readonly access: Access;
  readonly state: Extract<AccessState, { readonly kind: "signed_in" }>;
  /** How it stands with the choice of another area. */
  readonly opening: Opening;
}

/** Lets the person leave, and says in which area they work if they have several. */
export function SessionBar({ access, opening, state }: SessionBarProps) {
  const texts = useTexts().access;
  const { session, notOut } = state;
  const isSure = useChanging(access.watch.area.state) === "known";
  return (
    <>
      <button
        type="button"
        onClick={() => {
          void access.signOut();
        }}
      >
        {texts.sign_out}
      </button>
      {notOut !== undefined && (
        <div className="wide">
          <p role="status">{isSure ? texts.still_in : texts.perhaps_in}</p>
          <TroubleNote trouble={notOut} />
        </div>
      )}
      {session.areas.length > 1 && <Areas access={access} opening={opening} session={session} />}
    </>
  );
}
