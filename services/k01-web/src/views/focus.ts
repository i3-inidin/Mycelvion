// Where people go on who use the keyboard or a screen reader.

/**
 * Gives the focus to an element if nothing has it, because what a person has pressed is gone.
 * Without this, they would begin again at the top of the page.
 */
export function takeOver(element: HTMLElement | null, options?: FocusOptions): void {
  if (document.activeElement === document.body) {
    element?.focus(options);
  }
}
