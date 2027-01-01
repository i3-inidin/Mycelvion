// What K14 knows about a halt: why and by whom, when, and how it ended.

import type { ReactNode } from "react";

import type { FollowUp, Halt, Release, Return } from "../../domain/halts/halt.ts";
import { filled } from "../../languages/languages.ts";
import { useTexts } from "../language.ts";
import { momentOf } from "../times.ts";

/** Who stands for K14 itself, and for a rule of the platform, where otherwise a person stands. */
const PLATFORM = "s-k14";
const RULE = "s-k21";

/** The component that revokes action tokens. */
const TOKENS = "k19";

/** What the facts need. */
export interface HaltFactsProps {
  readonly halt: Halt;
  /** The pseudonym of the person in front of the page. */
  readonly person: string;
}

/** Everything else about a halt. People are pseudonyms: K01 knows no names for them. */
export function HaltFacts({ halt, person }: HaltFactsProps) {
  const { code, halt: texts } = useTexts();
  const { authors, created, ended, observationUntil, reason, release, review, state } = halt;
  const [first, second] = authors;
  return (
    <>
      <Fact name={texts.reason}>{texts.reasons[reason]}</Fact>
      {halt.text !== undefined && <Written text={halt.text} />}
      {reason === "state_lost" && state === "active" && <Restore />}
      <Fact name={texts.ordered}>
        {momentOf(created, code)}, {first !== undefined && <Author id={first} person={person} />}
      </Fact>
      {halt.since !== undefined && (
        <Fact name={halt.returned === undefined ? texts.since : texts.since_again}>
          {momentOf(halt.since, code)}
        </Fact>
      )}
      {halt.returned !== undefined && <Cause returned={halt.returned} />}
      {second !== undefined && (
        <Fact name={texts.confirmed}>
          <Author id={second} person={person} />
        </Fact>
      )}
      {review !== undefined && <Fact name={texts.review}>{review}</Fact>}
      {release !== undefined && <Approvals person={person} release={release} />}
      {state === "observation" && observationUntil !== undefined && (
        <Fact name={texts.observation_until}>{momentOf(observationUntil, code)}</Fact>
      )}
      {ended !== undefined && <Fact name={texts.ended}>{momentOf(ended, code)}</Fact>}
      {halt.followUps.map((followUp) => (
        <Fact key={followUp.component} name={nameOf(followUp, texts.follow_up)}>
          {followUp.done === undefined
            ? texts.follow_up.open
            : filled(texts.follow_up.done, { time: momentOf(followUp.done, code) })}
        </Fact>
      ))}
    </>
  );
}

/** One thing that is known about a halt. */
function Fact({ name, children }: { readonly name: string; readonly children: ReactNode }) {
  return (
    <p className="quiet">
      {name}: {children}
    </p>
  );
}

/** Words of a person. Nobody knows their language, and they are never shown as HTML. */
function Written({ text }: { readonly text: string }) {
  return (
    <blockquote className="written" dir="auto" lang="">
      {text}
    </blockquote>
  );
}

/** Who has done something: the person in front of the page, the platform, or somebody else. */
function Author({ id, person }: { readonly id: string; readonly person: string }) {
  const { author } = useTexts().halt;
  switch (id) {
    case person:
      return author.you;
    case PLATFORM:
      return author.platform;
    case RULE:
      return author.rule;
    default:
      return <code>{id}</code>;
  }
}

/** What has brought a halt back. The person cannot always see the other halt. */
function Cause({ returned }: { readonly returned: Return }) {
  const texts = useTexts().halt;
  const { halt, dimension, subject } = returned;
  return (
    <>
      {halt !== undefined && (
        <Fact name={texts.returned.by}>
          <code>{halt}</code>
        </Fact>
      )}
      {dimension !== undefined && subject !== undefined && (
        <Fact name={texts.returned.about}>
          {filled(dimension === "component" ? texts.returned.component : texts.scope[dimension], {
            target: subject,
          })}
        </Fact>
      )}
    </>
  );
}

/** Who has agreed that the halt ends, and why. */
function Approvals({ release, person }: { readonly release: Release; readonly person: string }) {
  const { code, halt: texts } = useTexts();
  return (
    <>
      {release.approvals.map(({ author, justification, time }) => (
        <div key={author}>
          <Fact name={texts.agreed}>
            {momentOf(time, code)}, <Author id={author} person={person} />
          </Fact>
          <Written text={justification} />
        </div>
      ))}
      <Fact name={texts.minutes}>{new Intl.NumberFormat(code).format(release.minutes)}</Fact>
    </>
  );
}

/** What has to be done before a halt ends that stands for lost data. K14 cannot check it. */
function Restore() {
  const { restore } = useTexts().halt;
  return (
    <>
      <p>{restore.text}</p>
      <ol>
        <li>{restore.before}</li>
        <li>{restore.keys}</li>
        <li>{restore.tokens}</li>
        <li>{restore.chain}</li>
        <li>{restore.units}</li>
        <li>{restore.rules}</li>
      </ol>
    </>
  );
}

function nameOf(
  { component }: FollowUp,
  texts: { readonly tokens: string; readonly other: string },
): string {
  return component === TOKENS
    ? texts.tokens
    : filled(texts.other, { component: component.toUpperCase() });
}
