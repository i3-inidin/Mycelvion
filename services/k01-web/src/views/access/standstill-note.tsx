// Tells everybody what stands still for them, whether or not they may do something about it.

import type { Standstill } from "../../domain/access/standstill.ts";
import { filled, type Texts } from "../../languages/languages.ts";
import { useTexts } from "../language.ts";
import { momentOf } from "../times.ts";

/** Says how far a halt reaches and since when. It is there before, so that a change is read out. */
export function StandstillNote({ halted }: { readonly halted: readonly Standstill[] }) {
  const texts = useTexts();
  return (
    <div className="wide" role="status">
      {halted.map((each) => (
        <p key={`${each.scope} ${each.area ?? ""} ${each.effect}`}>
          <strong>{reachOf(each, texts)}</strong>{" "}
          {each.since !== undefined &&
            filled(texts.standstill.since, { time: momentOf(each.since, texts.code) })}
        </p>
      ))}
    </div>
  );
}

function reachOf({ scope, area, effect }: Standstill, { standstill }: Texts): string {
  switch (scope) {
    case "installation":
      return standstill.installation[effect];
    case "area":
      return filled(standstill.area[effect], { area: area ?? "" });
    case "unknown":
      return standstill.unknown;
  }
}
