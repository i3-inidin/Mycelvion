// Addresses that others have written.

/** Where a sign-in begins, on the host of this application. */
const SIGN_IN = /^\/+sign-in(\/|$)/i;

/**
 * Tells whether an address of others may become a link. A source could name a script, or the
 * sign-in of this application. K01 takes a click here for a wish of the person and would begin a
 * sign-in at once, over a connection that somebody else has chosen.
 */
export function canBeOpened(address: string, ownHost: string): boolean {
  if (!/^https?:\/\//i.test(address) || !URL.canParse(address)) {
    return false;
  }
  const { hostname, pathname } = new URL(address);
  return hostname !== ownHost || !SIGN_IN.test(decoded(pathname));
}

/** Returns a path as K01 reads it, or as it is if nobody can read it. */
function decoded(path: string): string {
  try {
    return decodeURIComponent(path);
  } catch {
    return path;
  }
}
