// Says that something did not work.

import type { Trouble } from "../domain/trouble.ts";
import { PausedNote } from "./access/area-way.tsx";
import { useTexts } from "./language.ts";

/** Says what did not work, and with which reference somebody can find the cause. */
export function TroubleNote({ trouble }: { readonly trouble: Trouble }) {
  const { trouble: texts } = useTexts();
  return (
    <>
      <div className="trouble" role="alert">
        <p>{texts.text[trouble.text]}</p>
        {trouble.reference !== undefined && (
          <p>
            {texts.reference}: <code>{trouble.reference}</code>
          </p>
        )}
      </div>
      {trouble.text === "paused" && <PausedNote />}
    </>
  );
}
