// The parts of an answer, and the sources on which they rest.

import { type Claim, sourcesOf } from "../../domain/conversation/answer.ts";
import { filled } from "../../languages/languages.ts";
import { useTexts } from "../language.ts";
import { SourceList } from "./source-list.tsx";

/** What the parts of an answer need. */
export interface ClaimsProps {
  readonly claims: readonly Claim[];
  /** Which question of the conversation they answer. */
  readonly place: number;
}

/** The parts of an answer, each with the numbers of its sources, and the sources below. */
export function Claims({ claims, place }: ClaimsProps) {
  const texts = useTexts().source;
  const sources = sourcesOf(claims);
  const anchor = `source-${String(place)}-`;
  return (
    <>
      {claims.map((claim, index) => (
        <p key={index}>
          <span className="written" dir="auto" lang="">
            {claim.text}
          </span>
          {numbersOf(claim, sources).map((number) => (
            <a
              aria-label={filled(texts.number, { number })}
              className="number"
              href={`#${anchor}${number}`}
              key={number}
            >
              {number}
            </a>
          ))}
        </p>
      ))}
      <SourceList anchor={anchor} heading={texts.heading} sources={sources} />
    </>
  );
}

/** Returns the places of the sources of a part in the list below, each once. */
function numbersOf(claim: Claim, sources: ReturnType<typeof sourcesOf>): readonly string[] {
  const cited = new Set(claim.sources.map(({ passage }) => passage));
  return sources.flatMap(({ passage }, index) => (cited.has(passage) ? [String(index + 1)] : []));
}
