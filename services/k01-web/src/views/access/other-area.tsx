// The way on for somebody who wanted something on a page that shows another area than theirs.

import { createContext, useContext, useEffect, useRef, useState } from "react";

import type { Access } from "../../domain/access/access.ts";
import type { Trouble } from "../../domain/trouble.ts";
import { filled } from "../../languages/languages.ts";
import { takeOver } from "../focus.ts";
import { useTexts } from "../language.ts";
import { TroubleNote } from "../trouble-note.tsx";
import { useChanging } from "../use-changing.ts";
import { AreaWay } from "./area-way.tsx";

/** Who knows the area in which the person is, and the one that the page shows. */
export interface Standpoint {
  readonly access: Access;
  /** The area that the page shows. */
  readonly area: string;
}

/** Gives the way back to everything inside it. */
export const StandpointHere = createContext<Standpoint | undefined>(undefined);

/** What a note about a trouble needs. */
export interface TroubleHereProps {
  readonly trouble: Trouble;
}

/**
 * Says what did not work. If the person is in another area than the page shows, it lets them go
 * back to that one, where what they have entered is still there.
 */
export function TroubleHere({ trouble }: TroubleHereProps) {
  const standpoint = useContext(StandpointHere);
  if (standpoint === undefined || trouble.text !== "other_area") {
    return <TroubleNote trouble={trouble} />;
  }
  return <WayBack {...standpoint} refusal={trouble} />;
}

/** What the way back needs. */
interface WayBackProps extends Standpoint {
  /** Why the platform has refused something. It is out of date when the person is back. */
  readonly refusal: Trouble;
}

function WayBack({ access, area, refusal }: WayBackProps) {
  const texts = useTexts().access.other_area;
  const other = useChanging(access.watch.elsewhere);
  const [isMoving, setIsMoving] = useState(false);
  const [trouble, setTrouble] = useState<Trouble>();
  const place = useRef<HTMLDivElement>(null);
  const isBack = other === undefined;
  useEffect(() => {
    if (isBack) {
      // The button is gone with which the person has come back.
      takeOver(place.current);
    }
  }, [isBack]);

  async function goBack(): Promise<void> {
    setIsMoving(true);
    setTrouble(undefined);
    setTrouble(await access.chooseArea(area));
    setIsMoving(false);
  }

  return (
    <div ref={place} tabIndex={-1}>
      <p role="status">{isBack && filled(texts.back, { area })}</p>
      {!isBack && (
        <>
          <TroubleNote trouble={refusal} />
          <p>{filled(texts.where, { area, other })}</p>
          <p>
            <button
              aria-disabled={isMoving}
              className="first"
              type="button"
              onClick={() => {
                if (!isMoving) {
                  void goBack();
                }
              }}
            >
              {filled(texts.go_back, { area })}
            </button>{" "}
            <button
              aria-disabled={isMoving}
              type="button"
              onClick={() => {
                if (!isMoving) {
                  access.watch.goOnElsewhere();
                }
              }}
            >
              {filled(texts.go_on, { other })}
            </button>
          </p>
          {trouble !== undefined && (
            // Whoever is here already needs no other way to an area.
            <AreaWay value={undefined}>
              <TroubleNote trouble={trouble} />
            </AreaWay>
          )}
        </>
      )}
    </div>
  );
}
