// The way to an order, and how it stands with the order that is under way.

import { useEffect, useRef, useState } from "react";

import type { HaltBook } from "../../domain/halts/book.ts";
import { canConfirm } from "../../domain/halts/halt.ts";
import type { BookState } from "../../domain/halts/halts.ts";
import { SCOPES } from "../../domain/halts/order.ts";
import { OtherAreaNote } from "../access/other-area.tsx";
import { takeOver } from "../focus.ts";
import { useTexts } from "../language.ts";
import { TroubleNote } from "../trouble-note.tsx";
import { useChanging } from "../use-changing.ts";
import { OrderForm } from "./order-form.tsx";
import { Result } from "./order-result.tsx";

/** What the way to an order needs. */
export interface OrderWayProps {
  /** The area in which the person works. */
  readonly area: string;
  readonly book: HaltBook;
  readonly state: BookState;
}

/**
 * Lets a person halt something. If nobody says what they may halt, the page offers everything and
 * K14 decides: a halt must not wait for that.
 */
export function OrderWay({ area, book, state }: OrderWayProps) {
  const texts = useTexts().order;
  const { ordering, person } = book;
  const order = useChanging(ordering.state);
  const [isOpen, setIsOpen] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  const isDone = order.kind === "done";
  useEffect(() => {
    if (!isDone) {
      return undefined;
    }
    return () => {
      // The button is gone with which the person has asked for another order.
      takeOver(opener.current);
    };
  }, [isDone]);
  const { found, rights } = state;
  const scopes = rights?.order ?? SCOPES;
  if (order.kind === "done") {
    // Somebody else can have done something with the halt since then.
    const halt = found?.halts.find(({ id }) => id === order.halt.id) ?? order.halt;
    return (
      <Result
        ordered={{ halt, check: order.check }}
        person={person}
        onNext={() => {
          ordering.forget();
        }}
      />
    );
  }
  if (scopes.length === 0) {
    return null;
  }
  const isBusy = order.kind === "sending";
  return (
    <>
      <button
        aria-expanded={isOpen}
        ref={opener}
        type="button"
        onClick={() => {
          setIsOpen(!isOpen);
        }}
      >
        {texts.open}
      </button>
      <div hidden={!isOpen}>
        <OrderForm
          area={area}
          isBusy={isBusy}
          scopes={scopes}
          waiting={found?.halts.find((halt) => canConfirm(halt, { person, rights }))}
          onOrder={(wanted) => {
            void ordering.send(wanted);
          }}
        />
        <p role="status">{isBusy && texts.sending}</p>
        {order.kind === "failed" && (
          <>
            <TroubleNote trouble={order.trouble} />
            {order.trouble.text === "other_area" && <OtherAreaNote />}
            {order.trouble.text === "check_input" && <p>{texts.refused}</p>}
            <p>{order.isUncertain ? texts.uncertain : texts.not_done}</p>
          </>
        )}
      </div>
    </>
  );
}
