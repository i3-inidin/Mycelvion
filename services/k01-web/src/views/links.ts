// Which addresses of others the page shows as links.

import { canBeOpened } from "../domain/address.ts";

/** Tells whether an address of others becomes a link on the page that is open. */
export function isLink(address: string): boolean {
  return canBeOpened(address, location.hostname);
}
