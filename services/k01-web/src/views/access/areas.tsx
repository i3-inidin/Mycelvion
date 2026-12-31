// The part of the header in which people with several areas see where they work, and go elsewhere.

import { type ReactNode, useEffect, useRef, useState } from "react";

import type { Access, Session } from "../../domain/access/access.ts";
import type { Trouble } from "../../domain/trouble.ts";
import { filled } from "../../languages/languages.ts";
import { useTexts } from "../language.ts";
import { TroubleNote } from "../trouble-note.tsx";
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
  const [wish, setWish] = useState<Wish>();
  const { area, areas } = session;
  const { timesOpened, onOpen } = opening;
  const isOpen = timesOpened > 0;
  const isMoving = wish !== undefined && wish.trouble === undefined;

  async function goTo(to: string): Promise<void> {
    setWish({ to });
    const trouble = await access.chooseArea(to);
    // If it has worked, the application begins anew, and nothing of this is there any more.
    setWish(trouble && { to, trouble });
  }

  return (
    <>
      <p>{filled(texts.here, { area })}</p>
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
                    {filled(texts.go_to, { area: each })}
                  </button>
                </li>
              ))}
          </ul>
          <p role="status">{isMoving && filled(texts.moving, { area: wish.to })}</p>
          {wish?.trouble !== undefined && (
            // Whoever is here already needs no way to this place.
            <AreaWay value={undefined}>
              <TroubleNote trouble={wish.trouble} />
              <p>{filled(texts.still_here, { area, other: wish.to })}</p>
            </AreaWay>
          )}
        </Choice>
      )}
    </>
  );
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
