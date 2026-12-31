// The way from the state of the domain into the views.

import { useSyncExternalStore } from "react";

import type { Changing } from "../domain/changing.ts";

/** Returns a value that changes, and draws the view anew after every change. */
export function useChanging<T>(changing: Changing<T>): T {
  return useSyncExternalStore(changing.follow, changing.now);
}
