// The page on which people see what is halted (K01 LLD 2.1, K14 LLD 3.3 and 3.4).

import { useEffect } from "react";

import type { HaltBook } from "../../domain/halts/book.ts";
import { type Group, groupOf, GROUPS, type Halt } from "../../domain/halts/halt.ts";
import type { BookState, Found } from "../../domain/halts/halts.ts";
import { filled, type Texts } from "../../languages/languages.ts";
import { AreaWay } from "../access/area-way.tsx";
import { AgainButton } from "../again-button.tsx";
import { Headline } from "../headline.tsx";
import { useTexts } from "../language.ts";
import { momentOf } from "../times.ts";
import { TroubleNote } from "../trouble-note.tsx";
import { useChanging } from "../use-changing.ts";
import { HaltEntry } from "./halt-entry.tsx";

/** What the page needs. */
export interface HaltsPageProps {
  readonly book: HaltBook;
}

/**
 * The halts that the person may order or end. It never says that these are all, or that nothing is
 * halted: other people may see others.
 */
export function HaltsPage({ book }: HaltsPageProps) {
  const texts = useTexts();
  const state = useChanging(book.state);
  useEffect(() => {
    book.open();
    return () => {
      book.close();
    };
  }, [book]);
  const { found, missed, rights } = state;
  const isRefused = missed?.text === "not_allowed";
  const look = () => {
    void book.look();
  };
  return (
    // Another area does not help here: what is halted stays halted.
    <AreaWay value={undefined}>
      <Headline>{texts.halts.heading}</Headline>
      <p>{isRefused ? texts.halts.refused : texts.halts.introduction}</p>
      <p role="status">{sayingOf(state, texts)}</p>
      {missed !== undefined && <TroubleNote trouble={missed} />}
      {found !== undefined && <Age found={found} isOld={missed !== undefined} />}
      {missed === undefined ? (
        <button type="button" onClick={look}>
          {texts.halts.look_again}
        </button>
      ) : (
        <AgainButton trouble={missed} onAgain={look} />
      )}
      {rights?.isDecided === false && <p>{texts.halts.undecided}</p>}
      {found !== undefined && (
        <Groups halts={found.halts} lapsed={state.lapsed} person={book.person} />
      )}
    </AreaWay>
  );
}

/** Says from when the halts are, and whether some are missing. */
function Age({ found, isOld }: { readonly found: Found; readonly isOld: boolean }) {
  const { code, halts: texts } = useTexts();
  const time = momentOf(found.asOf, code);
  return (
    <>
      <p className="quiet">{filled(isOld ? texts.old : texts.as_of, { time })}</p>
      {!found.isComplete && <p>{texts.incomplete}</p>}
    </>
  );
}

/** What the halts need that are there. */
interface GroupsProps {
  readonly halts: readonly Halt[];
  /** The IDs of halts to whose end somebody had agreed, but no second person in time. */
  readonly lapsed: readonly string[];
  /** The pseudonym of the person. */
  readonly person: string;
}

/** All halts: first what waits for somebody, then what is in force, and at last what is over. */
function Groups({ halts, lapsed, person }: GroupsProps) {
  const { code, halts: texts } = useTexts();

  function entryOf(halt: Halt) {
    return (
      <HaltEntry halt={halt} isLapsed={lapsed.includes(halt.id)} key={halt.id} person={person} />
    );
  }

  const groups = new Map<Group, Halt[]>(GROUPS.map((group) => [group, []]));
  for (const halt of halts) {
    groups.get(groupOf(halt))?.push(halt);
  }
  const over = groups.get("over") ?? [];
  groups.delete("over");
  return (
    <>
      {[...groups].flatMap(([group, members]) =>
        members.length === 0
          ? []
          : [<h2 key={group}>{texts.group[group]}</h2>, ...members.map(entryOf)],
      )}
      {over.length > 0 && (
        <details>
          <summary>
            {filled(texts.over, { number: new Intl.NumberFormat(code).format(over.length) })}
          </summary>
          {over.map(entryOf)}
        </details>
      )}
    </>
  );
}

/** Returns what the page says about the halts, also to people who do not see it. */
function sayingOf({ found, isLooking, missed }: BookState, { halts: { saying } }: Texts): string {
  if (isLooking) {
    return saying.looking;
  }
  return found?.halts.length === 0 && missed === undefined ? saying.none : "";
}
