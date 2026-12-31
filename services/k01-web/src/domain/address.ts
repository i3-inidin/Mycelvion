// Addresses that others have written.

/** Tells whether a browser can open an address. A source could also name a script. */
export function canBeOpened(address: string): boolean {
  return /^https?:\/\//i.test(address);
}
