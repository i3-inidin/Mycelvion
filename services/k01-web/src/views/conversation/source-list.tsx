// Sources: where they are, how far people can rely on them, and what they say.

import { canBeOpened } from "../../domain/address.ts";
import type { Source } from "../../domain/conversation/answer.ts";
import { filled } from "../../languages/languages.ts";
import { useTexts } from "../language.ts";

/** What a list of sources needs. */
export interface SourceListProps {
  readonly heading: string;
  readonly sources: readonly Source[];
  /** The begin of the names to which the numbers in an answer lead; without it there are none. */
  readonly anchor?: string;
}

/** Sources under a heading; nothing at all if there are none. */
export function SourceList({ heading, sources, anchor }: SourceListProps) {
  const texts = useTexts().source;
  if (sources.length === 0) {
    return null;
  }
  const List = anchor === undefined ? "ul" : "ol";
  const opens = sources.some(({ address }) => address !== undefined && canBeOpened(address));
  return (
    <>
      <h3>{heading}</h3>
      {opens && <p className="quiet">{texts.new_tab}</p>}
      <List className="sources">
        {sources.map((source, index) => (
          <li
            id={anchor === undefined ? undefined : `${anchor}${String(index + 1)}`}
            key={index}
            tabIndex={-1}
          >
            <SourceEntry source={source} />
          </li>
        ))}
      </List>
    </>
  );
}

function SourceEntry({ source }: { readonly source: Source }) {
  const { source: texts, status, code } = useTexts();
  const { modified, validUntil, quote } = source;
  const days = new Intl.DateTimeFormat(code, { dateStyle: "medium" });
  const about = [status[source.status].name];
  if (modified !== undefined) {
    about.push(filled(texts.modified, { date: days.format(modified) }));
  }
  if (validUntil !== undefined) {
    about.push(filled(texts.valid_until, { date: days.format(validUntil) }));
  }
  return (
    <>
      <Original source={source} />
      <p className="quiet">{about.join(" · ")}</p>
      {quote !== undefined && (
        <details>
          <summary>{texts.quote}</summary>
          <blockquote className="written" dir="auto" lang="">
            {quote}
          </blockquote>
        </details>
      )}
    </>
  );
}

/** The title of an original. It is a link only if a browser can open the address. */
function Original({ source: { title, address } }: { readonly source: Source }) {
  const texts = useTexts().source;
  const name =
    title === undefined ? (
      texts.untitled
    ) : (
      <span dir="auto" lang="">
        {title}
      </span>
    );
  if (address === undefined) {
    return <p>{name}</p>;
  }
  if (canBeOpened(address)) {
    return (
      <p>
        <a href={address} rel="noreferrer" target="_blank">
          {name}
        </a>
      </p>
    );
  }
  return (
    <p>
      {name} <code>{address}</code>
    </p>
  );
}
