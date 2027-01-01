// The part of the header in which people with several areas see where they work, and go elsewhere.

import { type ReactNode, useEffect, useRef, useState } from "react";

import type { Access, Session } from "../../domain/access/access.ts";
import { isHalted } from "../../domain/access/standstill.ts";
import type { Trouble } from "../../domain/trouble.ts";
import { filled, type Texts } from "../../languages/languages.ts";
import { useTexts } from "../language.ts";
import { TroubleNote } from "../trouble-note.tsx";
import { useChanging } from "../use-changing.ts";
import { AreaWay, type Opening } from "./area-way.tsx";

/** What the areas need. */
export interface AreasProps {
  readonly access: Access;
  readonly opening: Opening;
  readonly session: Session;
}

/** The area to which a person wants to go, and why it did not work. */
interface Wish {
  readonly to: string;
  readonly trouble?: Trouble;
}

/** Says in which area a person works, and lets them choose another one. */
export function Areas({ access, opening, session }: AreasProps) {
  const texts = useTexts().access.areas;
  const halted = useChanging(access.watch.halted);
  const [wish, setWish] = useState<Wish>();
  const { area, areas } = session;
  const { timesOpened, onOpen } = opening;
  const isOpen = timesOpened > 0;
  const isMoving = wish !== undefined && wish.trouble === undefined;
  const isKnown = useChanging(access.watch.area.state) === "known";
  const other = useChanging(access.watch.elsewhere);

  async function goTo(to: string): Promise<void> {
    setWish({ to });
    const trouble = await access.chooseArea(to);
    // If it has worked, the application begins anew, and nothing of this is there any more.
    setWish(trouble && { to, trouble });
  }

  return (
    <>
      <p>
        {other === undefined
          ? filled(texts.here, { area })
          : filled(texts.elsewhere, { area, other })}
      </p>
      <button
        aria-disabled={isMoving}
        aria-expanded={isOpen}
        type="button"
        onClick={() => {
          if (!isMoving) {
            setWish(undefined);
            onOpen(!isOpen);
          }
        }}
      >
        {texts.change}
      </button>
      {isOpen && (
        <Choice key={timesOpened}>
          <p>{filled(texts.gone, { area })}</p>
          <ul className="choices">
            {areas
              .filter((each) => each !== area)
              .map((each) => (
                <li key={each}>
                  <button
                    aria-disabled={isMoving}
                    type="button"
                    onClick={() => {
                      if (!isMoving) {
                        void goTo(each);
                      }
                    }}
                  >
                    {filled(isHalted(halted, each) ? texts.go_to_halted : texts.go_to, {
                      area: each,
                    })}
                  </button>
                </li>
              ))}
          </ul>
          {wish?.trouble !== undefined && (
            // Whoever is here already needs no way to this place.
            <AreaWay value={undefined}>
              <TroubleNote trouble={wish.trouble} />
            </AreaWay>
          )}
          <p role="status">{wish !== undefined && sayingOf(wish, area, isKnown, texts)}</p>
        </Choice>
      )}
    </>
  );
}

/** Returns what there is to say to a person who wanted another area. */
function sayingOf(
  { to, trouble }: Wish,
  area: string,
  isKnown: boolean,
  texts: Texts["access"]["areas"],
): string {
  if (trouble === undefined) {
    return filled(texts.moving, { area: to });
  }
  return filled(isKnown ? texts.still_here : texts.unknown, { area, other: to });
}

/** The choice itself. Whoever asks for it goes on at its heading, wherever they were before. */
function Choice({ children }: { readonly children: ReactNode }) {
  const texts = useTexts().access.areas;
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    heading.current?.focus();
  }, []);
  return (
    <section aria-labelledby="areas" className="wide">
      <h2 id="areas" ref={heading} tabIndex={-1}>
        {texts.heading}
      </h2>
      {children}
    </section>
  );
}
