// The page in which the application runs; build/build.ts has written into it what it is made of.

import type { About } from "../../domain/about.ts";

/** Returns what the page says about the application. */
export function aboutThis(): About {
  return {
    version: attribute('meta[name="version"]', "content"),
    licences: attribute('link[rel="license"]', "href"),
  };
}

function attribute(selector: string, name: string): string {
  const value = document.querySelector(selector)?.getAttribute(name);
  if (value == null) {
    throw new Error(`the page has no ${selector} with ${name}`);
  }
  return value;
}
