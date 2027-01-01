// The page on which people see what is halted and end it (K01 LLD 2.1, K14 LLD 3.3 and 3.4).

import { useEffect } from "react";

import type { HaltBook } from "../../domain/halts/book.ts";
import { type Group, groupOf, GROUPS, type Halt } from "../../domain/halts/halt.ts";
import type { Act, BookState, Found } from "../../domain/halts/halts.ts";
import { filled, type Texts } from "../../languages/languages.ts";
import { AreaWay } from "../access/area-way.tsx";
import { AgainButton } from "../again-button.tsx";
import { Headline } from "../headline.tsx";
import { useTexts } from "../language.ts";
import { momentOf } from "../times.ts";
import { TroubleNote } from "../trouble-note.tsx";
import { useChanging } from "../use-changing.ts";
import { HaltEntry } from "./halt-entry.tsx";
import { OrderWay } from "./order-way.tsx";

/** What the page needs. */
export interface HaltsPageProps {
  /** The area in which the person works. */
  readonly area: string;
  readonly book: HaltBook;
}

/**
 * The halts that the person may order or end. It never says that these are all, or that nothing is
 * halted: other people may see others.
 */
export function HaltsPage({ area, book }: HaltsPageProps) {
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
      {!isRefused && (rights ?? found ?? missed) !== undefined && (
        <OrderWay area={area} book={book} state={state} />
      )}
      {found !== undefined && <Groups book={book} halts={found.halts} state={state} />}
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
  readonly book: HaltBook;
  readonly halts: readonly Halt[];
  readonly state: BookState;
}

/** All halts: first what waits for somebody, then what is in force, and at last what is over. */
function Groups({ book, halts, state }: GroupsProps) {
  const { code, halts: texts } = useTexts();
  const { failure, lapsed, open, rights, success } = state;

  function entryOf(halt: Halt) {
    return (
      <HaltEntry
        actor={{ person: book.person, rights }}
        failure={failure?.act.halt === halt.id ? failure : undefined}
        halt={halt}
        isBusy={open !== undefined}
        isLapsed={lapsed.includes(halt.id)}
        key={halt.id}
        success={success?.act.halt === halt.id ? success : undefined}
        onConfirm={() => {
          void book.confirm(halt);
        }}
        onRelease={(consent) => {
          void book.release(halt, consent);
        }}
      />
    );
  }

  const membersOf = (group: Group) => halts.filter((halt) => groupOf(halt) === group);
  const over = membersOf("over");
  return (
    <>
      {/* One list for all: a halt that goes to another group keeps what somebody writes. */}
      {GROUPS.flatMap((group) => {
        const members = membersOf(group).map(entryOf);
        return members.length === 0 ? [] : [<h2 key={group}>{texts.group[group]}</h2>, ...members];
      })}
      {over.length > 0 && (
        <details open={over.some(({ id }) => id === (failure ?? success)?.act.halt)}>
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
function sayingOf(state: BookState, { halts: { saying } }: Texts): string {
  const { found, isLooking, missed, open, success } = state;
  if (open !== undefined) {
    return saying[open.kind];
  }
  if (isLooking) {
    return saying.looking;
  }
  if (success !== undefined) {
    return doneBy(success.act.kind, success.halt, saying);
  }
  return found?.halts.length === 0 && missed === undefined ? saying.none : "";
}

/** Returns what holds after the person has confirmed a halt or agreed to its end. */
function doneBy(kind: Act["kind"], halt: Halt, saying: Texts["halts"]["saying"]): string {
  if (kind === "confirm") {
    return saying.confirmed;
  }
  return groupOf(halt) === "waiting" ? saying.agreed : saying.released;
}
