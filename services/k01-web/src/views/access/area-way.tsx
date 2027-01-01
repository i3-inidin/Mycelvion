// The way to another area from wherever a person needs it.

import { createContext, useContext, useState } from "react";

import type { Session } from "../../domain/access/access.ts";
import { filled } from "../../languages/languages.ts";
import { useTexts } from "../language.ts";

/** Where a person works, and how they get to the choice of another area. */
export interface Way {
  readonly area: string;
  /** Opens the choice, and leads the person there. */
  readonly open: () => void;
}

/** Gives the way to everything inside it. Without one there is no other area for the person. */
export const AreaWay = createContext<Way | undefined>(undefined);

/** How it stands with the choice of another area. */
export interface Opening {
  /** How many times somebody has asked for the choice since it was closed. */
  readonly timesOpened: number;
  /** Opens and closes the choice. */
  readonly onOpen: (isOpen: boolean) => void;
  /** Undefined if the person has only one area. */
  readonly way: Way | undefined;
}

/** Keeps whether the choice of another area is open, and returns the way to it. */
export function useOpening({ area, areas }: Session): Opening {
  const [timesOpened, setTimesOpened] = useState(0);
  const open = () => {
    setTimesOpened((times) => times + 1);
  };
  return {
    timesOpened,
    onOpen: (isOpen) => {
      setTimesOpened(isOpen ? 1 : 0);
    },
    way: areas.length > 1 ? { area, open } : undefined,
  };
}

/** Leads to the choice of another area, if there is one. */
export function AreaButton() {
  const texts = useTexts().access.areas;
  const way = useContext(AreaWay);
  return (
    way !== undefined && (
      <button type="button" onClick={way.open}>
        {texts.change}
      </button>
    )
  );
}

/**
 * Tells somebody for whom something is paused that another area may not be. An error does not say
 * how far a halt reaches, and what the session says about it can be a minute old.
 */
export function PausedNote() {
  const texts = useTexts().access.areas;
  const way = useContext(AreaWay);
  return (
    way !== undefined && (
      <>
        <p>{filled(texts.paused, { area: way.area })}</p>
        <AreaButton />
      </>
    )
  );
}
