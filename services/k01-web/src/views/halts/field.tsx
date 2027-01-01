// One field of a form, with its hint and with what is wrong with it.

import { type ReactNode, type RefObject, useEffect } from "react";

/** What a field needs. */
export interface FieldProps {
  readonly id: string;
  readonly label: string;
  readonly hint?: string | undefined;
  /** What is wrong with it, in words. */
  readonly fault?: string | undefined;
}

/** A label, a control and what belongs to it. The control has the attributes of controlOf. */
export function Field(props: FieldProps & { readonly children: ReactNode }) {
  const { id, label, hint, fault, children } = props;
  return (
    <>
      <label htmlFor={id}>{label}</label>
      {children}
      {hint !== undefined && (
        <p className="quiet" id={`${id}-hint`}>
          {hint}
        </p>
      )}
      {fault !== undefined && (
        <p className="fault" id={`${id}-fault`} role="alert">
          {fault}
        </p>
      )}
    </>
  );
}

/** What connects a control with its field. */
export interface ControlAttributes {
  readonly id: string;
  readonly "aria-describedby": string | undefined;
  readonly "aria-invalid": boolean;
}

/** Returns the attributes of the control in a field. */
export function controlOf({ id, hint, fault }: Omit<FieldProps, "label">): ControlAttributes {
  const about = [
    ...(hint === undefined ? [] : [`${id}-hint`]),
    ...(fault === undefined ? [] : [`${id}-fault`]),
  ];
  return {
    id,
    "aria-describedby": about.length === 0 ? undefined : about.join(" "),
    "aria-invalid": fault !== undefined,
  };
}

/** Leads the person to the first field with which something is wrong. */
export function useWayToFault(form: RefObject<HTMLFormElement | null>, faults: object): void {
  useEffect(() => {
    if (Object.keys(faults).length > 0) {
      form.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus();
    }
  }, [form, faults]);
}
